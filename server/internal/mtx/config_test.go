package mtx

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestConfigBindsLoopbackAndDisablesUnusedServers(t *testing.T) {
	c := NewConfig(Options{
		Ports:         PortsFromBase(18000, 8189),
		AuthURL:       "http://127.0.0.1:18080/internal/mediamtx/auth",
		RecordingsDir: "/recordings",
		HookCommand:   "easyeye hook",
	})
	yes := true
	c.Paths["cam_1_main"] = Path{Source: "rtsp://u:p@cam/1", RTSPTransport: "tcp", Record: &yes}
	out, err := c.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"rtmp", "srt", "moq", "playback", "metrics", "pprof"} {
		if m[k] != false {
			t.Errorf("%s should be disabled, got %v", k, m[k])
		}
	}
	for _, k := range []string{"apiAddress", "rtspAddress", "hlsAddress", "webrtcAddress"} {
		if s, _ := m[k].(string); !strings.HasPrefix(s, "127.0.0.1:") {
			t.Errorf("%s must bind loopback, got %q", k, s)
		}
	}
	if m["authMethod"] != "http" {
		t.Errorf("authMethod = %v", m["authMethod"])
	}
	if ex, ok := m["authHTTPExclude"].([]any); !ok || len(ex) != 0 {
		t.Errorf("authHTTPExclude must be empty, got %v", m["authHTTPExclude"])
	}
	if p := PortsFromBase(18000, 8189); p.RTSP != 18554 || p.API != 19997 {
		t.Errorf("ports %+v", p)
	}
}

func TestConfigEscapesValues(t *testing.T) {
	c := NewConfig(Options{Ports: PortsFromBase(18000, 8189), RecordingsDir: "/r", HookCommand: "h"})
	evil := "rtsp://cam/x\nauthMethod: internal"
	c.Paths["cam_1_main"] = Path{Source: evil}
	out, err := c.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	var back Config
	if err := yaml.Unmarshal(out, &back); err != nil {
		t.Fatal(err)
	}
	if back.AuthMethod != "http" || back.Paths["cam_1_main"].Source != evil {
		t.Fatalf("value escaped incorrectly: %+v", back)
	}
}
