package motion

import (
	"strings"
	"testing"
)

func TestRasterize(t *testing.T) {
	// 左上角的时间水印：x 0～0.3，y 0～0.1
	m := Rasterize([]Polygon{{{0, 0}, {0.3, 0}, {0.3, 0.1}, {0, 0.1}}}, W, H)
	n := 0
	for _, v := range m {
		if v {
			n++
		}
	}
	// 178×0.3 ≈ 53 列，100×0.1 = 10 行
	if n < 520 || n > 550 || !m[0] || m[W-1] || m[20*W] {
		t.Fatalf("masked %d pixels", n)
	}
	// 三角形：右下半个画面
	m = Rasterize([]Polygon{{{1, 0}, {1, 1}, {0, 1}}}, W, H)
	if m[0] || !m[W*H-1] || !m[(H-2)*W+W/2] || m[10*W+10] {
		t.Fatal("triangle")
	}
	if Rasterize(nil, W, H) != nil {
		t.Fatal("no masks should give nil")
	}
}

func TestValidateMasks(t *testing.T) {
	ok := []Polygon{{{0, 0}, {1, 0}, {1, 1}}}
	if err := ValidateMasks(ok); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]Polygon{
		"points": {{{0, 0}, {1, 1}}},
		"range":  {{{0, 0}, {1.2, 0}, {1, 1}}},
	} {
		if err := ValidateMasks(bad); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	if ParseMasks("not json") != nil || len(ParseMasks(`[[{"x":0,"y":0},{"x":1,"y":0},{"x":1,"y":1}]]`)) != 1 {
		t.Fatal("parse")
	}
}

func TestDecodeArgs(t *testing.T) {
	sub := strings.Join(DecodeArgs("rtsp://u:p@127.0.0.1:18554/cam_1_sub", false), " ")
	if !strings.Contains(sub, "-rtsp_transport tcp") || !strings.Contains(sub, "fps=5,scale=178:100") || strings.Contains(sub, "nokey") {
		t.Fatal(sub)
	}
	key := strings.Join(DecodeArgs("rtsp://u:p@127.0.0.1:18554/cam_1_main", true), " ")
	if !strings.Contains(key, "-skip_frame nokey") || !strings.Contains(key, "-fps_mode passthrough") || strings.Contains(key, "fps=5") {
		t.Fatal(key)
	}
}
