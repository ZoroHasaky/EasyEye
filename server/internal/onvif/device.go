package onvif

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DeviceInfo 是 GetDeviceInformation 的结果。
type DeviceInfo struct {
	Manufacturer    string `xml:"Manufacturer"`
	Model           string `xml:"Model"`
	FirmwareVersion string `xml:"FirmwareVersion"`
	SerialNumber    string `xml:"SerialNumber"`
}

// Profile 是一个媒体配置（一路码流）。
type Profile struct {
	Token  string
	Name   string
	Codec  string // H264、H265、JPEG 等，没有视频编码配置时为空
	Width  int
	Height int
	FPS    float64
}

// SyncClock 用无需认证的 GetSystemDateAndTime 读取摄像头时间，记下与本机的时间差（docs/03 §3.3）。
// 读不到时不报错：多数摄像头时钟准确，摘要仍可能通过。返回的错误只有不可达一种。
func (c *Client) SyncClock(ctx context.Context) error {
	var out struct {
		DateTime struct {
			UTC struct {
				Date struct {
					Year  int `xml:"Year"`
					Month int `xml:"Month"`
					Day   int `xml:"Day"`
				} `xml:"Date"`
				Time struct {
					Hour   int `xml:"Hour"`
					Minute int `xml:"Minute"`
					Second int `xml:"Second"`
				} `xml:"Time"`
			} `xml:"UTCDateTime"`
		} `xml:"GetSystemDateAndTimeResponse>SystemDateAndTime"`
	}
	sent := time.Now()
	err := c.call(ctx, c.Device, `<tds:GetSystemDateAndTime/>`, &out, false)
	if errors.Is(err, ErrUnreachable) {
		return err
	}
	u := out.DateTime.UTC
	if err != nil || u.Date.Year < 2000 {
		return nil
	}
	cam := time.Date(u.Date.Year, time.Month(u.Date.Month), u.Date.Day, u.Time.Hour, u.Time.Minute, u.Time.Second, 0, time.UTC)
	c.offset = cam.Sub(sent.Add(time.Since(sent) / 2))
	return nil
}

// ClockOffset 返回 SyncClock 测得的时间差（摄像头减本机）。
func (c *Client) ClockOffset() time.Duration { return c.offset }

func (c *Client) DeviceInformation(ctx context.Context) (DeviceInfo, error) {
	var out struct {
		Info DeviceInfo `xml:"GetDeviceInformationResponse"`
	}
	err := c.call(ctx, c.Device, `<tds:GetDeviceInformation/>`, &out, true)
	return trimInfo(out.Info), err
}

func trimInfo(d DeviceInfo) DeviceInfo {
	return DeviceInfo{
		Manufacturer: strings.TrimSpace(d.Manufacturer), Model: strings.TrimSpace(d.Model),
		FirmwareVersion: strings.TrimSpace(d.FirmwareVersion), SerialNumber: strings.TrimSpace(d.SerialNumber),
	}
}

// mediaService 用 GetServices 找媒体服务地址，旧设备不支持时用 GetCapabilities。地址的主机部分换成探测用的地址：
// 很多摄像头返回的主机名不对（docs/03 §3.3）。
func (c *Client) mediaService(ctx context.Context) (string, error) {
	if c.media != "" {
		return c.media, nil
	}
	var services struct {
		Resp struct {
			Service []struct {
				Namespace string `xml:"Namespace"`
				XAddr     string `xml:"XAddr"`
			} `xml:"Service"`
		} `xml:"GetServicesResponse"`
	}
	err := c.call(ctx, c.Device, `<tds:GetServices><tds:IncludeCapability>false</tds:IncludeCapability></tds:GetServices>`, &services, true)
	if errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrUnreachable) {
		return "", err
	}
	for _, s := range services.Resp.Service {
		if strings.TrimSpace(s.Namespace) == nsMedia {
			c.media = c.rehost(s.XAddr)
		}
	}
	if c.media == "" {
		var caps struct {
			Resp struct {
				Media struct {
					XAddr string `xml:"XAddr"`
				} `xml:"Capabilities>Media"`
			} `xml:"GetCapabilitiesResponse"`
		}
		err := c.call(ctx, c.Device, `<tds:GetCapabilities><tds:Category>Media</tds:Category></tds:GetCapabilities>`, &caps, true)
		if err != nil {
			return "", err
		}
		c.media = c.rehost(caps.Resp.Media.XAddr)
	}
	if c.media == "" {
		return "", errors.New("onvif: device has no media service")
	}
	return c.media, nil
}

// rehost 把设备返回的地址中的主机和端口换成探测用的（端口不同时保留设备给的端口）。
func (c *Client) rehost(addr string) string {
	addr = strings.TrimSpace(strings.Fields(addr + " ")[0])
	u, err := url.Parse(addr)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	dev, _ := url.Parse(c.Device)
	port := u.Port()
	if port == "" || port == "80" {
		port = dev.Port()
	}
	u.Host = net.JoinHostPort(dev.Hostname(), port)
	u.Scheme = dev.Scheme
	return u.String()
}

func (c *Client) Profiles(ctx context.Context) ([]Profile, error) {
	media, err := c.mediaService(ctx)
	if err != nil {
		return nil, err
	}
	var out struct {
		Resp struct {
			Profiles []struct {
				Token string `xml:"token,attr"`
				Name  string `xml:"Name"`
				Video *struct {
					Encoding   string `xml:"Encoding"`
					Resolution struct {
						Width  int `xml:"Width"`
						Height int `xml:"Height"`
					} `xml:"Resolution"`
					RateControl struct {
						FrameRateLimit float64 `xml:"FrameRateLimit"`
					} `xml:"RateControl"`
				} `xml:"VideoEncoderConfiguration"`
			} `xml:"Profiles"`
		} `xml:"GetProfilesResponse"`
	}
	if err := c.call(ctx, media, `<trt:GetProfiles/>`, &out, true); err != nil {
		return nil, err
	}
	var list []Profile
	for _, p := range out.Resp.Profiles {
		if p.Token == "" {
			continue
		}
		pr := Profile{Token: p.Token, Name: strings.TrimSpace(p.Name)}
		if v := p.Video; v != nil {
			pr.Codec = strings.ToUpper(strings.TrimSpace(v.Encoding))
			if pr.Codec == "H.264" {
				pr.Codec = "H264"
			}
			pr.Width, pr.Height, pr.FPS = v.Resolution.Width, v.Resolution.Height, v.RateControl.FrameRateLimit
		}
		list = append(list, pr)
	}
	return list, nil
}

// StreamURI 返回一个 Profile 的 RTSP 地址（RTP over RTSP，单播）。主机换成探测用的地址，去掉地址中的账号密码。
func (c *Client) StreamURI(ctx context.Context, token string) (string, error) {
	media, err := c.mediaService(ctx)
	if err != nil {
		return "", err
	}
	var out struct {
		URI string `xml:"GetStreamUriResponse>MediaUri>Uri"`
	}
	body := `<trt:GetStreamUri><trt:StreamSetup><tt:Stream>RTP-Unicast</tt:Stream><tt:Transport><tt:Protocol>RTSP</tt:Protocol></tt:Transport></trt:StreamSetup>` +
		`<trt:ProfileToken>` + escape(token) + `</trt:ProfileToken></trt:GetStreamUri>`
	if err := c.call(ctx, media, body, &out, true); err != nil {
		return "", err
	}
	return c.fixStreamURL(out.URI, "rtsp", "rtsps")
}

// SnapshotURI 返回一个 Profile 的 JPEG 截图地址。摄像头不支持时返回错误。
func (c *Client) SnapshotURI(ctx context.Context, token string) (string, error) {
	media, err := c.mediaService(ctx)
	if err != nil {
		return "", err
	}
	var out struct {
		URI string `xml:"GetSnapshotUriResponse>MediaUri>Uri"`
	}
	if err := c.call(ctx, media, `<trt:GetSnapshotUri><trt:ProfileToken>`+escape(token)+`</trt:ProfileToken></trt:GetSnapshotUri>`, &out, true); err != nil {
		return "", err
	}
	return c.fixStreamURL(out.URI, "http", "https")
}

// fixStreamURL 把设备返回的地址的主机换成探测用的 IP（保留端口），去掉账号密码，并检查协议。
func (c *Client) fixStreamURL(raw string, schemes ...string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", errors.New("onvif: device returned an invalid address")
	}
	ok := false
	for _, s := range schemes {
		ok = ok || strings.EqualFold(u.Scheme, s)
	}
	if !ok {
		return "", errors.New("onvif: device returned an unexpected address scheme: " + u.Scheme)
	}
	dev, _ := url.Parse(c.Device)
	u.Scheme = strings.ToLower(u.Scheme)
	if p := u.Port(); p != "" {
		u.Host = net.JoinHostPort(dev.Hostname(), p)
	} else {
		u.Host = dev.Hostname()
		if strings.Contains(u.Host, ":") {
			u.Host = "[" + u.Host + "]"
		}
	}
	u.User = nil
	return u.String(), nil
}

// ChooseStreams 选出主码流和子码流（docs/03 §3.3）：分辨率最高的作为主码流；剩下的里面优先选 H.264、分辨率最高的作为子码流。
// 不认识的编码（例如 JPEG）不参与。只有一个 Profile 时没有子码流。
func ChooseStreams(profiles []Profile) (main, sub *Profile) {
	var video []Profile
	for _, p := range profiles {
		if p.Codec == "H264" || p.Codec == "H265" {
			video = append(video, p)
		}
	}
	if len(video) == 0 {
		return nil, nil
	}
	sort.SliceStable(video, func(i, j int) bool { return video[i].Width*video[i].Height > video[j].Width*video[j].Height })
	main = &video[0]
	rest := video[1:]
	for i := range rest {
		if rest[i].Codec == "H264" {
			return main, &rest[i]
		}
	}
	if len(rest) > 0 {
		return main, &rest[0]
	}
	return main, nil
}

// Resolution 返回 "1920×1080" 这样的写法，未知时为空。
func (p Profile) Resolution() string {
	if p.Width == 0 || p.Height == 0 {
		return ""
	}
	return strconv.Itoa(p.Width) + "×" + strconv.Itoa(p.Height)
}

// maxSnapshot 限制截图大小
const maxSnapshot = 8 << 20

// FetchSnapshot 下载 SnapshotURI 返回的 JPEG。摄像头要求认证时按质询用 HTTP Digest 或 Basic。
func (c *Client) FetchSnapshot(ctx context.Context, uri string) ([]byte, error) {
	get := func(authz string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, uri, nil)
		if err != nil {
			return nil, err
		}
		if authz != "" {
			req.Header.Set("Authorization", authz)
		}
		return c.HTTP.Do(req)
	}
	resp, err := get("")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	if resp.StatusCode == http.StatusUnauthorized && c.Username != "" {
		ch := resp.Header.Get("WWW-Authenticate")
		resp.Body.Close()
		var authz string
		switch {
		case strings.HasPrefix(strings.ToLower(ch), "digest "):
			u, _ := url.Parse(uri)
			if authz, err = digestAuth(ch, http.MethodGet, u.RequestURI(), c.Username, c.Password); err != nil {
				return nil, err
			}
		case strings.HasPrefix(strings.ToLower(ch), "basic "):
			req, _ := http.NewRequest(http.MethodGet, uri, nil)
			req.SetBasicAuth(c.Username, c.Password)
			authz = req.Header.Get("Authorization")
		default:
			return nil, ErrUnauthorized
		}
		if resp, err = get(authz); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUnreachable, err)
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("onvif: snapshot HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSnapshot+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSnapshot || len(data) < 4 || data[0] != 0xff || data[1] != 0xd8 {
		return nil, errors.New("onvif: snapshot is not a JPEG image")
	}
	return data, nil
}
