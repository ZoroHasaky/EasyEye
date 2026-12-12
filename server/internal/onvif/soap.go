// Package onvif 是精简的 ONVIF 客户端（docs/03 §3.3）：只实现添加摄像头和截图需要的 6 个操作，以及 WS-Discovery。
package onvif

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // WS-UsernameToken 摘要规定用 SHA-1 #nosec G505
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	nsDevice = "http://www.onvif.org/ver10/device/wsdl"
	nsMedia  = "http://www.onvif.org/ver10/media/wsdl"
	nsSchema = "http://www.onvif.org/ver10/schema"
	// maxResponse 限制摄像头返回的报文大小
	maxResponse = 1 << 20
)

var (
	// ErrUnreachable 表示地址不可达，或者对方不是 ONVIF 设备
	ErrUnreachable = errors.New("onvif: device unreachable")
	// ErrUnauthorized 表示用户名或密码错误
	ErrUnauthorized = errors.New("onvif: unauthorized")
)

// Fault 是摄像头返回的 SOAP 错误。
type Fault struct {
	Code    string // 例如 ter:ActionNotSupported
	Message string
}

func (f *Fault) Error() string { return "onvif fault " + f.Code + ": " + f.Message }

// Client 调用一台摄像头的 ONVIF 服务。不能同时在多个协程中使用。
type Client struct {
	// Device 是设备服务地址，例如 http://192.168.1.64/onvif/device_service
	Device   string
	Username string
	Password string
	HTTP     *http.Client

	offset time.Duration // 摄像头时钟减本机时钟，生成 WS-UsernameToken 时用
	digest bool          // 摄像头只接受 HTTP Digest 认证
	media  string        // 媒体服务地址
	mu     sync.Mutex
}

// NewClient 返回访问 host:port 的客户端。
func NewClient(host string, port int, username, password string, hc *http.Client) *Client {
	if hc == nil {
		hc = defaultHTTP
	}
	return &Client{
		Device:   "http://" + net.JoinHostPort(host, fmt.Sprint(port)) + "/onvif/device_service",
		Username: username, Password: password, HTTP: hc,
	}
}

// defaultHTTP 不跟随跳转：设备返回的跳转地址不可信。
var defaultHTTP = &http.Client{
	Timeout:       8 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// call 调用一个操作，把响应的 Body 中第一个元素解析到 out（可以为 nil）。auth 为 false 时不带认证信息。
func (c *Client) call(ctx context.Context, endpoint, body string, out any, auth bool) error {
	if !auth || c.Username == "" {
		resp, err := c.post(ctx, endpoint, body, false, "")
		if err != nil {
			return err
		}
		return resp.decode(out)
	}
	if !c.digest {
		resp, err := c.post(ctx, endpoint, body, true, "")
		if err != nil {
			return err
		}
		switch {
		case resp.status == http.StatusUnauthorized && resp.challenge() != "":
			c.digest = true
			return c.callDigest(ctx, endpoint, body, out, resp.challenge())
		case resp.unauthorized():
			// WS-UsernameToken 被拒绝：不带它再请求一次，摄像头要求 HTTP Digest 时会返回质询
			plain, err := c.post(ctx, endpoint, body, false, "")
			if err != nil {
				return err
			}
			if plain.status == http.StatusUnauthorized && plain.challenge() != "" {
				c.digest = true
				return c.callDigest(ctx, endpoint, body, out, plain.challenge())
			}
			return ErrUnauthorized
		}
		return resp.decode(out)
	}
	return c.callDigest(ctx, endpoint, body, out, "")
}

func (c *Client) callDigest(ctx context.Context, endpoint, body string, out any, challenge string) error {
	if challenge == "" {
		resp, err := c.post(ctx, endpoint, body, false, "")
		if err != nil {
			return err
		}
		if resp.status != http.StatusUnauthorized || resp.challenge() == "" {
			return resp.decode(out)
		}
		challenge = resp.challenge()
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return err
	}
	authz, err := digestAuth(challenge, http.MethodPost, u.RequestURI(), c.Username, c.Password)
	if err != nil {
		return err
	}
	resp, err := c.post(ctx, endpoint, body, false, authz)
	if err != nil {
		return err
	}
	if resp.status == http.StatusUnauthorized || resp.unauthorized() {
		return ErrUnauthorized
	}
	return resp.decode(out)
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func (c *Client) post(ctx context.Context, endpoint, body string, wssec bool, authz string) (*response, error) {
	var env bytes.Buffer
	env.WriteString(`<?xml version="1.0" encoding="UTF-8"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"`)
	env.WriteString(` xmlns:tds="` + nsDevice + `" xmlns:trt="` + nsMedia + `" xmlns:tt="` + nsSchema + `">`)
	if wssec {
		env.WriteString("<s:Header>")
		env.WriteString(c.security())
		env.WriteString("</s:Header>")
	}
	env.WriteString("<s:Body>" + body + "</s:Body></s:Envelope>")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &env)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/soap+xml; charset=utf-8")
	if authz != "" {
		req.Header.Set("Authorization", authz)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	return &response{status: resp.StatusCode, header: resp.Header, body: data}, nil
}

// security 生成 WS-UsernameToken 摘要认证头。摄像头时钟不准时摘要会被拒绝，所以按读到的时间差生成时间戳。
func (c *Client) security() string {
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	created := time.Now().Add(c.offset).UTC().Format("2006-01-02T15:04:05.000Z")
	h := sha1.New() //nolint:gosec // 见导入处 #nosec G401
	h.Write(nonce)
	h.Write([]byte(created))
	h.Write([]byte(c.Password))
	return `<wsse:Security s:mustUnderstand="1" xmlns:wsse="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd"` +
		` xmlns:wsu="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd"><wsse:UsernameToken>` +
		"<wsse:Username>" + escape(c.Username) + "</wsse:Username>" +
		`<wsse:Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest">` +
		base64.StdEncoding.EncodeToString(h.Sum(nil)) + "</wsse:Password>" +
		`<wsse:Nonce EncodingType="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-soap-message-security-1.0#Base64Binary">` +
		base64.StdEncoding.EncodeToString(nonce) + "</wsse:Nonce>" +
		"<wsu:Created>" + created + "</wsu:Created></wsse:UsernameToken></wsse:Security>"
}

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (r *response) challenge() string {
	for _, v := range r.header.Values("WWW-Authenticate") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(v)), "digest ") {
			return v
		}
	}
	return ""
}

// unauthorized 判断响应是不是认证失败：401，或者 SOAP 错误码为 NotAuthorized 一类。
func (r *response) unauthorized() bool {
	if r.status == http.StatusUnauthorized {
		return true
	}
	f, _ := parseEnvelope(r.body)
	if f == nil || f.fault == nil {
		return false
	}
	code := strings.ToLower(f.fault.Code + " " + f.fault.Message)
	return strings.Contains(code, "notauthorized") || strings.Contains(code, "failedauthentication") ||
		strings.Contains(code, "not authorized") || strings.Contains(code, "authority failure")
}

func (r *response) decode(out any) error {
	env, err := parseEnvelope(r.body)
	if err != nil {
		if r.status == http.StatusUnauthorized {
			return ErrUnauthorized
		}
		return fmt.Errorf("%w: HTTP %d, not a SOAP response", ErrUnreachable, r.status)
	}
	if env.fault != nil {
		return env.fault
	}
	if r.status == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if r.status >= 300 {
		return fmt.Errorf("onvif: HTTP %d", r.status)
	}
	if out == nil {
		return nil
	}
	// Body 中的内容可能有多个兄弟元素，放进一个虚拟的根元素再解析；out 的字段按 Body 下的元素名写路径
	inner := append(append([]byte("<body>"), env.inner...), "</body>"...)
	if err := xml.Unmarshal(inner, out); err != nil {
		return fmt.Errorf("onvif: decode response: %w", err)
	}
	return nil
}

type parsedEnvelope struct {
	fault *Fault
	inner []byte // Body 的内容
}

// parseEnvelope 解析 SOAP 报文。只按元素的本地名称匹配，不同厂商的命名空间前缀不同。
func parseEnvelope(data []byte) (*parsedEnvelope, error) {
	var env struct {
		XMLName xml.Name
		Body    struct {
			Inner []byte `xml:",innerxml"`
			Fault *struct {
				Code struct {
					Value   string `xml:"Value"`
					Subcode struct {
						Value   string `xml:"Value"`
						Subcode struct {
							Value string `xml:"Value"`
						} `xml:"Subcode"`
					} `xml:"Subcode"`
				} `xml:"Code"`
				Reason struct {
					Text string `xml:"Text"`
				} `xml:"Reason"`
				// SOAP 1.1
				FaultCode   string `xml:"faultcode"`
				FaultString string `xml:"faultstring"`
			} `xml:"Fault"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(data, &env); err != nil {
		return nil, err
	}
	if env.XMLName.Local != "Envelope" {
		return nil, errors.New("not a SOAP envelope")
	}
	out := &parsedEnvelope{inner: env.Body.Inner}
	if f := env.Body.Fault; f != nil {
		code := f.Code.Value
		for _, sub := range []string{f.Code.Subcode.Value, f.Code.Subcode.Subcode.Value} {
			if sub != "" {
				code = sub
			}
		}
		out.fault = &Fault{Code: strings.TrimSpace(code + f.FaultCode), Message: strings.TrimSpace(f.Reason.Text + f.FaultString)}
	}
	return out, nil
}
