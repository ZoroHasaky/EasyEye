package onvif

import (
	"context"
	"crypto/sha1" //nolint:gosec // 校验 WS-UsernameToken 摘要
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// fakeCamera 模拟一台 ONVIF 摄像头。clock 是摄像头的时间；digestOnly 时只接受 HTTP Digest；
// legacy 时不支持 GetServices，只支持 GetCapabilities。
type fakeCamera struct {
	t          *testing.T
	user, pass string
	clock      time.Time
	digestOnly bool
	legacy     bool
	srv        *httptest.Server
	calls      []string
}

func newFakeCamera(t *testing.T) *fakeCamera {
	f := &fakeCamera{t: t, user: "admin", pass: "S3cret!", clock: time.Now().Add(-37 * time.Minute)}
	f.srv = httptest.NewServer(f)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeCamera) client() *Client {
	u, _ := url.Parse(f.srv.URL)
	var port int
	fmt.Sscan(u.Port(), &port)
	return NewClient("127.0.0.1", port, f.user, f.pass, nil)
}

func soap(body string) string {
	return `<?xml version="1.0"?><SOAP-ENV:Envelope xmlns:SOAP-ENV="http://www.w3.org/2003/05/soap-envelope"` +
		` xmlns:tds="http://www.onvif.org/ver10/device/wsdl" xmlns:trt="http://www.onvif.org/ver10/media/wsdl"` +
		` xmlns:tt="http://www.onvif.org/ver10/schema"><SOAP-ENV:Body>` + body + `</SOAP-ENV:Body></SOAP-ENV:Envelope>`
}

const notAuthorized = `<SOAP-ENV:Fault><SOAP-ENV:Code><SOAP-ENV:Value>SOAP-ENV:Sender</SOAP-ENV:Value>` +
	`<SOAP-ENV:Subcode><SOAP-ENV:Value>ter:NotAuthorized</SOAP-ENV:Value></SOAP-ENV:Subcode></SOAP-ENV:Code>` +
	`<SOAP-ENV:Reason><SOAP-ENV:Text xml:lang="en">Sender not Authorized</SOAP-ENV:Text></SOAP-ENV:Reason></SOAP-ENV:Fault>`

func (f *fakeCamera) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s := string(body)
	op := ""
	for _, name := range []string{"GetSystemDateAndTime", "GetDeviceInformation", "GetServices", "GetCapabilities", "GetProfiles", "GetStreamUri", "GetSnapshotUri"} {
		if strings.Contains(s, ":"+name) {
			op = name
		}
	}
	f.calls = append(f.calls, op)
	w.Header().Set("Content-Type", "application/soap+xml")
	if op == "GetSystemDateAndTime" {
		u := f.clock.UTC()
		fmt.Fprint(w, soap(fmt.Sprintf(`<tds:GetSystemDateAndTimeResponse><tds:SystemDateAndTime><tt:UTCDateTime>`+
			`<tt:Time><tt:Hour>%d</tt:Hour><tt:Minute>%d</tt:Minute><tt:Second>%d</tt:Second></tt:Time>`+
			`<tt:Date><tt:Year>%d</tt:Year><tt:Month>%d</tt:Month><tt:Day>%d</tt:Day></tt:Date></tt:UTCDateTime>`+
			`</tds:SystemDateAndTime></tds:GetSystemDateAndTimeResponse>`, u.Hour(), u.Minute(), u.Second(), u.Year(), u.Month(), u.Day())))
		return
	}
	if !f.authorized(r, s) {
		if f.digestOnly {
			w.Header().Set("WWW-Authenticate", `Digest realm="cam", qop="auth", nonce="abc123", opaque="xyz"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, soap(notAuthorized))
		return
	}
	// 返回的地址主机名不对：192.168.0.99 是摄像头另一块网卡的地址
	switch op {
	case "GetDeviceInformation":
		fmt.Fprint(w, soap(`<tds:GetDeviceInformationResponse><tds:Manufacturer>TP-LINK</tds:Manufacturer>`+
			`<tds:Model> TL-IPC44AW </tds:Model><tds:FirmwareVersion>1.0.3</tds:FirmwareVersion><tds:SerialNumber>1</tds:SerialNumber>`+
			`<tds:HardwareId>1.0</tds:HardwareId></tds:GetDeviceInformationResponse>`))
	case "GetServices":
		if f.legacy {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, soap(`<SOAP-ENV:Fault><SOAP-ENV:Code><SOAP-ENV:Value>SOAP-ENV:Receiver</SOAP-ENV:Value><SOAP-ENV:Subcode><SOAP-ENV:Value>ter:ActionNotSupported</SOAP-ENV:Value></SOAP-ENV:Subcode></SOAP-ENV:Code><SOAP-ENV:Reason><SOAP-ENV:Text>no</SOAP-ENV:Text></SOAP-ENV:Reason></SOAP-ENV:Fault>`))
			return
		}
		fmt.Fprint(w, soap(`<tds:GetServicesResponse><tds:Service><tds:Namespace>http://www.onvif.org/ver10/device/wsdl</tds:Namespace>`+
			`<tds:XAddr>http://192.168.0.99/onvif/device_service</tds:XAddr></tds:Service>`+
			`<tds:Service><tds:Namespace>http://www.onvif.org/ver10/media/wsdl</tds:Namespace>`+
			`<tds:XAddr>http://192.168.0.99/onvif/media_service</tds:XAddr></tds:Service></tds:GetServicesResponse>`))
	case "GetCapabilities":
		fmt.Fprint(w, soap(`<tds:GetCapabilitiesResponse><tds:Capabilities><tt:Media><tt:XAddr>http://192.168.0.99/onvif/Media</tt:XAddr></tt:Media></tds:Capabilities></tds:GetCapabilitiesResponse>`))
	case "GetProfiles":
		if !strings.HasPrefix(r.URL.Path, "/onvif/media") && r.URL.Path != "/onvif/Media" {
			f.t.Errorf("GetProfiles sent to %s", r.URL.Path)
		}
		fmt.Fprint(w, soap(`<trt:GetProfilesResponse>`+
			profileXML("profile_2", "minor", "H264", 640, 360)+profileXML("profile_1", "main", "H265", 2560, 1440)+
			profileXML("profile_3", "jpeg", "JPEG", 320, 180)+`</trt:GetProfilesResponse>`))
	case "GetStreamUri":
		tok := between(s, "ProfileToken>", "</")
		fmt.Fprint(w, soap(`<trt:GetStreamUriResponse><trt:MediaUri><tt:Uri>rtsp://admin:x@192.168.0.99:554/stream`+
			map[string]string{"profile_1": "1", "profile_2": "2"}[tok]+`</tt:Uri></trt:MediaUri></trt:GetStreamUriResponse>`))
	case "GetSnapshotUri":
		fmt.Fprint(w, soap(`<trt:GetSnapshotUriResponse><trt:MediaUri><tt:Uri>http://192.168.0.99/snap.jpg</tt:Uri></trt:MediaUri></trt:GetSnapshotUriResponse>`))
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func profileXML(token, name, codec string, w, h int) string {
	return fmt.Sprintf(`<trt:Profiles token="%s" fixed="true"><tt:Name>%s</tt:Name><tt:VideoEncoderConfiguration token="v">`+
		`<tt:Encoding>%s</tt:Encoding><tt:Resolution><tt:Width>%d</tt:Width><tt:Height>%d</tt:Height></tt:Resolution>`+
		`<tt:RateControl><tt:FrameRateLimit>15</tt:FrameRateLimit></tt:RateControl></tt:VideoEncoderConfiguration></trt:Profiles>`, token, name, codec, w, h)
}

func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	s = s[i+len(a):]
	if j := strings.Index(s, b); j >= 0 {
		return s[:j]
	}
	return s
}

// authorized 校验 WS-UsernameToken（时间戳要在摄像头时钟的 ±5 秒内）或 HTTP Digest。
func (f *fakeCamera) authorized(r *http.Request, body string) bool {
	if f.digestOnly {
		a := r.Header.Get("Authorization")
		if !strings.HasPrefix(a, "Digest ") {
			return false
		}
		p := parseChallenge(a)
		want, _ := digestWith(p["cnonce"], `Digest realm="cam", qop="auth", nonce="abc123", opaque="xyz"`, r.Method, r.URL.RequestURI(), f.user, f.pass)
		return p["response"] != "" && p["response"] == parseChallenge(want)["response"] && p["opaque"] == "xyz"
	}
	var env struct {
		Token struct {
			Username string `xml:"Username"`
			Password string `xml:"Password"`
			Nonce    string `xml:"Nonce"`
			Created  string `xml:"Created"`
		} `xml:"Header>Security>UsernameToken"`
	}
	if xml.Unmarshal([]byte(body), &env) != nil || env.Token.Username != f.user {
		return false
	}
	created, err := time.Parse(time.RFC3339Nano, env.Token.Created)
	if err != nil || created.Sub(f.clock).Abs() > 5*time.Second {
		return false
	}
	nonce, _ := base64.StdEncoding.DecodeString(env.Token.Nonce)
	h := sha1.New() //nolint:gosec
	h.Write(nonce)
	h.Write([]byte(env.Token.Created))
	h.Write([]byte(f.pass))
	return base64.StdEncoding.EncodeToString(h.Sum(nil)) == env.Token.Password
}

func TestClientWSUsernameToken(t *testing.T) {
	f := newFakeCamera(t)
	c := f.client()
	ctx := context.Background()
	if err := c.SyncClock(ctx); err != nil {
		t.Fatal(err)
	}
	if off := c.ClockOffset(); (off + 37*time.Minute).Abs() > 2*time.Second {
		t.Fatalf("clock offset %v, want about -37m", off)
	}
	info, err := c.DeviceInformation(ctx)
	if err != nil || info.Manufacturer != "TP-LINK" || info.Model != "TL-IPC44AW" {
		t.Fatalf("device info %+v %v", info, err)
	}
	profiles, err := c.Profiles(ctx)
	if err != nil || len(profiles) != 3 {
		t.Fatalf("profiles %+v %v", profiles, err)
	}
	main, sub := ChooseStreams(profiles)
	if main == nil || main.Token != "profile_1" || main.Codec != "H265" || sub == nil || sub.Token != "profile_2" || sub.Resolution() != "640×360" {
		t.Fatalf("main %+v sub %+v", main, sub)
	}
	uri, err := c.StreamURI(ctx, main.Token)
	if err != nil || uri != "rtsp://127.0.0.1:554/stream1" {
		t.Fatalf("stream uri %q %v", uri, err)
	}
	snap, err := c.SnapshotURI(ctx, sub.Token)
	if u, _ := url.Parse(f.srv.URL); err != nil || snap != "http://127.0.0.1/snap.jpg" || u == nil {
		t.Fatalf("snapshot uri %q %v", snap, err)
	}

	// 密码错误
	bad := f.client()
	bad.Password = "wrong"
	_ = bad.SyncClock(ctx)
	if _, err := bad.DeviceInformation(ctx); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong password: %v", err)
	}
	// 不读摄像头时间：时钟差 37 分钟，摘要被拒绝
	if _, err := f.client().DeviceInformation(ctx); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("without clock sync: %v", err)
	}
}

func TestClientDigestAndLegacy(t *testing.T) {
	f := newFakeCamera(t)
	f.digestOnly, f.legacy = true, true
	c := f.client()
	ctx := context.Background()
	_ = c.SyncClock(ctx)
	info, err := c.DeviceInformation(ctx)
	if err != nil || info.Model != "TL-IPC44AW" {
		t.Fatalf("digest device info %+v %v", info, err)
	}
	profiles, err := c.Profiles(ctx) // GetServices 不支持，改用 GetCapabilities
	if err != nil || len(profiles) != 3 {
		t.Fatalf("legacy profiles %+v %v", profiles, err)
	}
	bad := f.client()
	bad.Password = "wrong"
	if _, err := bad.DeviceInformation(ctx); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("digest wrong password: %v", err)
	}
}

func TestClientUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html>router login</html>")
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	var port int
	fmt.Sscan(u.Port(), &port)
	c := NewClient("127.0.0.1", port, "admin", "x", nil)
	if _, err := c.DeviceInformation(context.Background()); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("not an onvif device: %v", err)
	}
	srv.Close()
	if err := c.SyncClock(context.Background()); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("closed port: %v", err)
	}
}

func TestChooseStreams(t *testing.T) {
	m, s := ChooseStreams([]Profile{{Token: "a", Codec: "H265", Width: 1920, Height: 1080}, {Token: "b", Codec: "H265", Width: 640, Height: 360}, {Token: "c", Codec: "H264", Width: 320, Height: 180}})
	if m.Token != "a" || s.Token != "c" {
		t.Fatalf("prefer an H.264 sub stream: %v %v", m.Token, s.Token)
	}
	m, s = ChooseStreams([]Profile{{Token: "a", Codec: "H264", Width: 1920, Height: 1080}})
	if m.Token != "a" || s != nil {
		t.Fatal("single profile")
	}
	if m, _ := ChooseStreams([]Profile{{Token: "j", Codec: "JPEG"}}); m != nil {
		t.Fatal("jpeg only")
	}
}

func TestDigestChallenge(t *testing.T) {
	p := parseChallenge(`Digest realm="a \"b\"", nonce=xyz, qop="auth,auth-int", algorithm=SHA-256`)
	if p["realm"] != `a "b"` || p["nonce"] != "xyz" || p["qop"] != "auth,auth-int" || p["algorithm"] != "SHA-256" {
		t.Fatalf("%v", p)
	}
	// RFC 2617 §3.5 的例子
	h, err := digestWith("0a4f113b", `Digest realm="testrealm@host.com", qop="auth,auth-int", nonce="dcd98b7102dd2f0e8b11d0f600bfb0c093", opaque="5ccc069c403ebaf9f0171e9517f40e41"`,
		"GET", "/dir/index.html", "Mufasa", "Circle Of Life")
	if err != nil || parseChallenge(h)["response"] != "6629fae49393a05397450978507c4ef1" {
		t.Fatalf("%s %v", h, err)
	}
}

func TestParseProbeMatches(t *testing.T) {
	msg := `<?xml version="1.0"?><SOAP-ENV:Envelope xmlns:SOAP-ENV="http://www.w3.org/2003/05/soap-envelope" xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery">` +
		`<SOAP-ENV:Body><d:ProbeMatches><d:ProbeMatch><d:Types>dn:NetworkVideoTransmitter</d:Types>` +
		`<d:Scopes>onvif://www.onvif.org/type/video_encoder onvif://www.onvif.org/name/TP-IPC onvif://www.onvif.org/hardware/C200 </d:Scopes>` +
		`<d:XAddrs>http://169.254.1.2:2020/onvif/device_service http://192.168.10.93:2020/onvif/device_service</d:XAddrs>` +
		`</d:ProbeMatch></d:ProbeMatches></SOAP-ENV:Body></SOAP-ENV:Envelope>`
	got := ParseProbeMatches([]byte(msg), "192.168.10.93")
	if len(got) != 1 || got[0].Address != "192.168.10.93" || got[0].Port != 2020 || got[0].Name != "TP-IPC" || got[0].Model != "C200" ||
		got[0].XAddr != "http://192.168.10.93:2020/onvif/device_service" {
		t.Fatalf("%+v", got)
	}
	// 真实设备的响应：TP-Link 摄像头（fn 上抓到，地址已替换）和同一网络中的群晖 NAS
	real, _ := os.ReadFile("testdata/probematch-tplink.xml")
	if got := ParseProbeMatches(real, "192.168.1.64"); len(got) != 1 || got[0].Port != 2020 || got[0].Name != "TP-IPC" {
		t.Fatalf("tp-link reply %+v", got)
	}
	nas, _ := os.ReadFile("testdata/probematch-nas.xml")
	if got := ParseProbeMatches(nas, "192.168.1.10"); len(got) != 0 {
		t.Fatalf("a NAS is not a camera: %+v", got)
	}
	if ParseProbeMatches([]byte("garbage"), "1.2.3.4") != nil {
		t.Fatal("garbage")
	}
	if !strings.Contains(string(probeMessage(newMessageID())), "NetworkVideoTransmitter") {
		t.Fatal("probe")
	}
}

// 摄像头返回的报文不可信：解析时不能崩溃（docs/04 §10）。
func FuzzParseEnvelope(f *testing.F) {
	f.Add([]byte(soap(notAuthorized)))
	f.Add([]byte(soap(`<trt:GetProfilesResponse>` + profileXML("a", "b", "H264", 1, 1) + `</trt:GetProfilesResponse>`)))
	f.Fuzz(func(t *testing.T, data []byte) {
		r := &response{status: 200, header: http.Header{}, body: data}
		var out struct {
			URI string `xml:"GetStreamUriResponse>MediaUri>Uri"`
		}
		_ = r.decode(&out)
		_ = r.unauthorized()
	})
}

func FuzzParseProbeMatches(f *testing.F) {
	f.Add([]byte(`<Envelope><Body><ProbeMatches><ProbeMatch><XAddrs>http://1.2.3.4:80/x</XAddrs><Scopes>onvif://www.onvif.org/name/%zz</Scopes></ProbeMatch></ProbeMatches></Body></Envelope>`))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, d := range ParseProbeMatches(data, "10.0.0.1") {
			if d.Address != "10.0.0.1" || d.Port <= 0 || d.Port > 65535 || len(d.Name) > 64 {
				t.Fatalf("%+v", d)
			}
		}
	})
}

func FuzzDigestChallenge(f *testing.F) {
	f.Add(`Digest realm="x", nonce="y", qop="auth"`)
	f.Fuzz(func(t *testing.T, ch string) {
		_, _ = digestAuth(ch, "POST", "/onvif/device_service", "u", "p")
	})
}

func TestFetchSnapshot(t *testing.T) {
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 1, 2, 3}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := r.Header.Get("Authorization")
		if !strings.HasPrefix(a, "Digest ") {
			w.Header().Set("WWW-Authenticate", `Digest realm="cam", qop="auth", nonce="n1"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p := parseChallenge(a)
		want, _ := digestWith(p["cnonce"], `Digest realm="cam", qop="auth", nonce="n1"`, "GET", r.URL.RequestURI(), "admin", "pw")
		if p["response"] != parseChallenge(want)["response"] {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/html" {
			fmt.Fprint(w, "<html>")
			return
		}
		_, _ = w.Write(jpeg)
	}))
	defer srv.Close()
	c := &Client{Username: "admin", Password: "pw", HTTP: srv.Client()}
	got, err := c.FetchSnapshot(context.Background(), srv.URL+"/snap.jpg?x=1")
	if err != nil || string(got) != string(jpeg) {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := c.FetchSnapshot(context.Background(), srv.URL+"/html"); err == nil {
		t.Fatal("non-JPEG accepted")
	}
	c.Password = "wrong"
	if _, err := c.FetchSnapshot(context.Background(), srv.URL+"/snap.jpg"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong password: %v", err)
	}
}
