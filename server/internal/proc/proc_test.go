package proc

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestLineLoggerSplitsAndDeduplicates(t *testing.T) {
	var buf bytes.Buffer
	l := newLineLogger(slog.New(slog.NewTextHandler(&buf, nil)), "ffmpeg")
	_, _ = l.Write([]byte("first line\r\nsecond "))
	_, _ = l.Write([]byte("half\nfirst line\n"))
	_, _ = l.Write([]byte("tail without newline"))
	l.flush()

	out := buf.String()
	if strings.Count(out, "first line") != 1 {
		t.Errorf("duplicate line not suppressed:\n%s", out)
	}
	for _, want := range []string{"second half", "tail without newline", "proc=ffmpeg"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
