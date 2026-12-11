package camera

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"easyeye/internal/apierr"
	"easyeye/internal/onvif"
)

// ONVIF 探测的错误码（docs/03 §3.3）。
var (
	ErrOnvifUnreachable  = apierr.New(http.StatusBadGateway, "onvif_unreachable", "no ONVIF service found at this address")
	ErrOnvifUnauthorized = apierr.New(http.StatusBadGateway, "camera_unauthorized", "camera rejected the username or password")
	ErrOnvifNoStream     = apierr.New(http.StatusBadGateway, "onvif_no_stream", "camera reported no H.264 or H.265 stream")
)

// OnvifPorts 是按 IP 探测时依次尝试的端口：80、2020（TP-Link）、8000、8080、8899（docs/03 §3.3）。
var OnvifPorts = []int{80, 2020, 8000, 8080, 8899}

const (
	onvifProbeTimeout    = 20 * time.Second
	onvifDiscoverTimeout = 3 * time.Second
)

var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,62}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,62}[A-Za-z0-9])?)*$`)

// OnvifInput 是按 IP 探测的参数。Port 为 0 时依次尝试 OnvifPorts。
type OnvifInput struct {
	Host     string
	Port     int
	Username string
	Password string
}

// OnvifStream 是 ONVIF 返回的一路码流。
type OnvifStream struct {
	URL     string // 不含账号密码
	Codec   string
	Width   int
	Height  int
	FPS     float64
	Profile string
}

// OnvifResult 是按 IP 探测的结果。
type OnvifResult struct {
	Port         int
	Manufacturer string
	Model        string
	Firmware     string
	Brand        string // brands.json 中的 ID，没有对应的品牌时为空
	Main         OnvifStream
	Sub          *OnvifStream
	// Streams 是全部可用的码流，主码流和子码流也在其中，供用户手动选择
	Streams []OnvifStream
}

// checkHost 校验用户填写的摄像头地址：只能是 IP 或主机名，不能是本机（防止借 ONVIF 请求访问内部端口）。
func checkHost(host string) (string, error) {
	host = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]"))
	if a, err := netip.ParseAddr(host); err == nil {
		a = a.Unmap()
		if a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() || a.IsLinkLocalMulticast() {
			return "", fieldError("host", "host must be the camera's address")
		}
		return a.String(), nil
	}
	if len(host) > 253 || !hostName.MatchString(host) || isLoopback(host) {
		return "", fieldError("host", "host must be an IP address or host name, without port or scheme")
	}
	return host, nil
}

// ProbeOnvif 按 IP 用 ONVIF 读取设备信息和码流地址（docs/03 §3.3）。
func (s *Service) ProbeOnvif(ctx context.Context, in OnvifInput) (OnvifResult, error) {
	host, err := s.checkHost(in.Host)
	if err != nil {
		return OnvifResult{}, err
	}
	if in.Port < 0 || in.Port > 65535 {
		return OnvifResult{}, fieldError("port", "port must be 1-65535")
	}
	if len(in.Username) > 128 || len(in.Password) > 128 {
		return OnvifResult{}, fieldError("username", "username and password must be at most 128 bytes")
	}
	ctx, cancel := context.WithTimeout(ctx, onvifProbeTimeout)
	defer cancel()

	ports := s.onvifPorts
	if in.Port != 0 {
		ports = []int{in.Port}
	}
	// 先用无需认证的 GetSystemDateAndTime 找到端口，同时得到时钟差
	var (
		c    *onvif.Client
		port int
	)
	for _, p := range ports {
		cl := onvif.NewClient(host, p, in.Username, in.Password, onvifHTTP)
		pctx, pcancel := context.WithTimeout(ctx, 4*time.Second)
		err := cl.SyncClock(pctx)
		pcancel()
		if err == nil {
			c, port = cl, p
			break
		}
	}
	if c == nil {
		return OnvifResult{}, ErrOnvifUnreachable
	}
	res := OnvifResult{Port: port}
	info, err := c.DeviceInformation(ctx)
	if err != nil {
		return res, onvifError(err)
	}
	res.Manufacturer, res.Model, res.Firmware = info.Manufacturer, info.Model, info.FirmwareVersion
	res.Brand = BrandOf(info.Manufacturer)
	profiles, err := c.Profiles(ctx)
	if err != nil {
		return res, onvifError(err)
	}
	main, sub := onvif.ChooseStreams(profiles)
	if main == nil {
		return res, ErrOnvifNoStream
	}
	for _, p := range profiles {
		if p.Codec != "H264" && p.Codec != "H265" {
			continue
		}
		u, err := c.StreamURI(ctx, p.Token)
		if err != nil {
			return res, onvifError(err)
		}
		st := OnvifStream{URL: u, Codec: p.Codec, Width: p.Width, Height: p.Height, FPS: p.FPS, Profile: p.Token}
		res.Streams = append(res.Streams, st)
		switch p.Token {
		case main.Token:
			res.Main = st
		case tokenOf(sub):
			s := st
			res.Sub = &s
		}
	}
	return res, nil
}

func tokenOf(p *onvif.Profile) string {
	if p == nil {
		return "\x00"
	}
	return p.Token
}

func onvifError(err error) error {
	switch {
	case errors.Is(err, onvif.ErrUnauthorized):
		return ErrOnvifUnauthorized
	case errors.Is(err, onvif.ErrUnreachable):
		return ErrOnvifUnreachable
	}
	e := apierr.New(http.StatusBadGateway, "onvif_error", "ONVIF error: "+err.Error())
	e.Err = err
	return e
}

// onvifHTTP 不跟随跳转，单次请求最长 8 秒。
var onvifHTTP = &http.Client{
	Timeout:       8 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// DiscoveredCamera 是局域网发现的一台摄像头。
type DiscoveredCamera struct {
	Host  string
	Port  int
	Name  string
	Model string
	Added bool // 已经添加过（主码流地址的主机相同）
}

// DiscoverOnvif 在局域网中发现 ONVIF 摄像头（WS-Discovery），标出已经添加过的。
func (s *Service) DiscoverOnvif(ctx context.Context) ([]DiscoveredCamera, error) {
	found, err := onvif.Discover(ctx, onvifDiscoverTimeout)
	if err != nil {
		return nil, err
	}
	cams, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	var hosts []string
	for _, c := range cams {
		if u, err := url.Parse(c.MainUrl); err == nil {
			hosts = append(hosts, u.Hostname())
		}
	}
	out := make([]DiscoveredCamera, 0, len(found))
	for _, d := range found {
		out = append(out, DiscoveredCamera{Host: d.Address, Port: d.Port, Name: d.Name, Model: d.Model, Added: slices.Contains(hosts, d.Address)})
	}
	slices.SortFunc(out, func(a, b DiscoveredCamera) int {
		x, _ := netip.ParseAddr(a.Host)
		y, _ := netip.ParseAddr(b.Host)
		return x.Compare(y)
	})
	return out, nil
}
