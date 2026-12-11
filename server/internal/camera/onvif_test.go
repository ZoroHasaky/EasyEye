package camera

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 模拟一台不需要认证的 ONVIF 摄像头：只回答 ProbeOnvif 用到的操作。
func fakeOnvif(t *testing.T, wantUser string) int {
	t.Helper()
	env := func(body string) string {
		return `<?xml version="1.0"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body>` + body + `</s:Body></s:Envelope>`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body := string(b)
		if !strings.Contains(body, "GetSystemDateAndTime") && !strings.Contains(body, "<wsse:Username>"+wantUser+"</wsse:Username>") {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, env(`<s:Fault><s:Code><s:Value>s:Sender</s:Value><s:Subcode><s:Value>ter:NotAuthorized</s:Value></s:Subcode></s:Code><s:Reason><s:Text>no</s:Text></s:Reason></s:Fault>`))
			return
		}
		switch {
		case strings.Contains(body, "GetSystemDateAndTime"):
			fmt.Fprint(w, env(`<GetSystemDateAndTimeResponse/>`))
		case strings.Contains(body, "GetDeviceInformation"):
			fmt.Fprint(w, env(`<GetDeviceInformationResponse><Manufacturer>HIKVISION</Manufacturer><Model>DS-2CD</Model><FirmwareVersion>V5</FirmwareVersion></GetDeviceInformationResponse>`))
		case strings.Contains(body, "GetServices"):
			fmt.Fprint(w, env(`<GetServicesResponse><Service><Namespace>http://www.onvif.org/ver10/media/wsdl</Namespace><XAddr>http://10.9.9.9/onvif/Media</XAddr></Service></GetServicesResponse>`))
		case strings.Contains(body, "GetProfiles"):
			p := func(tok, codec string, w, h int) string {
				return fmt.Sprintf(`<Profiles token="%s"><Name>%s</Name><VideoEncoderConfiguration><Encoding>%s</Encoding><Resolution><Width>%d</Width><Height>%d</Height></Resolution></VideoEncoderConfiguration></Profiles>`, tok, tok, codec, w, h)
			}
			fmt.Fprint(w, env(`<GetProfilesResponse>`+p("Profile_1", "H264", 1920, 1080)+p("Profile_2", "H264", 640, 360)+`</GetProfilesResponse>`))
		case strings.Contains(body, "GetStreamUri"):
			ch := "101"
			if strings.Contains(body, "Profile_2") {
				ch = "102"
			}
			fmt.Fprint(w, env(`<GetStreamUriResponse><MediaUri><Uri>rtsp://10.9.9.9:554/Streaming/Channels/`+ch+`</Uri></MediaUri></GetStreamUriResponse>`))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	var n int
	fmt.Sscan(port, &n)
	return n
}

func TestProbeOnvif(t *testing.T) {
	s, _, _ := newTestService(t)
	ctx := context.Background()
	port := fakeOnvif(t, "admin")
	s.checkHost = func(h string) (string, error) { return h, nil }
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	_, cp, _ := net.SplitHostPort(closed.Addr().String())
	closed.Close()
	var closedPort int
	fmt.Sscan(cp, &closedPort)
	s.onvifPorts = []int{closedPort, port} // 第一个端口不通，换下一个

	res, err := s.ProbeOnvif(ctx, OnvifInput{Host: "127.0.0.1", Username: "admin", Password: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Port != port || res.Brand != "hikvision" || res.Model != "DS-2CD" ||
		res.Main.URL != "rtsp://127.0.0.1:554/Streaming/Channels/101" || res.Sub == nil ||
		res.Sub.URL != "rtsp://127.0.0.1:554/Streaming/Channels/102" || len(res.Streams) != 2 {
		t.Fatalf("%+v", res)
	}
	if _, err := s.ProbeOnvif(ctx, OnvifInput{Host: "127.0.0.1", Port: port, Username: "guest"}); !errors.Is(err, ErrOnvifUnauthorized) {
		t.Fatalf("wrong user: %v", err)
	}
	if _, err := s.ProbeOnvif(ctx, OnvifInput{Host: "127.0.0.1", Port: closedPort}); !errors.Is(err, ErrOnvifUnreachable) {
		t.Fatalf("closed port: %v", err)
	}
}

func TestCheckHost(t *testing.T) {
	for _, ok := range []string{"192.168.1.64", "cam.local", "[fe80::1]"} {
		if _, err := checkHost(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"127.0.0.1", "localhost", "0.0.0.0", "::1", "192.168.1.64:80", "http://192.168.1.64", "239.255.255.250", "a b"} {
		if _, err := checkHost(bad); err == nil {
			t.Errorf("%s: want error", bad)
		}
	}
}

func TestBrands(t *testing.T) {
	if len(Brands()) < 5 {
		t.Fatal("brands not loaded")
	}
	for _, b := range Brands() {
		if b.ID == "" || b.Name == "" || !strings.Contains(b.Main, "{host}") {
			t.Errorf("brand %+v", b)
		}
	}
	if BrandOf("TP-Link") != "tplink" || BrandOf("HIKVISION") != "hikvision" || BrandOf("Acme") != "" {
		t.Fatal("BrandOf")
	}
}
