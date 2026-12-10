package config

import (
	"log/slog"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestDefaults(t *testing.T) {
	c, err := parse(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPPort != 8800 || c.DataDir != "/data" || c.RecordingsDir != "/recordings" || c.LogLevel != slog.LevelInfo {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestOverrides(t *testing.T) {
	c, err := parse(env(map[string]string{
		"EASYEYE_HTTP_PORT":      "9000",
		"EASYEYE_DATA_DIR":       "/tmp/d",
		"EASYEYE_RECORDINGS_DIR": "/tmp/r",
		"EASYEYE_LOG_LEVEL":      "debug",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPPort != 9000 || c.DataDir != "/tmp/d" || c.RecordingsDir != "/tmp/r" || c.LogLevel != slog.LevelDebug {
		t.Fatalf("overrides not applied: %+v", c)
	}
}

func TestInvalid(t *testing.T) {
	for _, m := range []map[string]string{
		{"EASYEYE_HTTP_PORT": "0"},
		{"EASYEYE_HTTP_PORT": "70000"},
		{"EASYEYE_HTTP_PORT": "abc"},
		{"EASYEYE_LOG_LEVEL": "loud"},
	} {
		if _, err := parse(env(m)); err == nil {
			t.Errorf("expected error for %v", m)
		}
	}
}
