package motion

import (
	"math/rand"
	"testing"
	"time"
)

const W, H = 178, 100

// scene 生成带轻微噪声的背景，在 (x, y) 处画一个边长 size 的亮块（size 为 0 时不画）。
func scene(rng *rand.Rand, base byte, x, y, size int) []byte {
	f := make([]byte, W*H)
	for i := range f {
		f[i] = base + byte(rng.Intn(5))
	}
	for yy := y; yy < y+size && yy < H; yy++ {
		for xx := x; xx < x+size && xx < W; xx++ {
			f[yy*W+xx] = 230
		}
	}
	return f
}

func TestStaticSceneHasNoMotion(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	d := New(Config{Width: W, Height: H, Sensitivity: 5})
	for i := 0; i < 100; i++ {
		if r := d.Feed(scene(rng, 80, 0, 0, 0)); r.Motion {
			t.Fatalf("frame %d: false motion, score %.4f", i, r.Score)
		}
	}
}

func TestMovingObjectDetected(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	d := New(Config{Width: W, Height: H, Sensitivity: 5})
	for i := 0; i < 20; i++ {
		d.Feed(scene(rng, 80, 0, 0, 0))
	}
	hits := 0
	for i := 0; i < 20; i++ { // 一个 15×15 的物体从左往右移动，约占画面 1.3%
		if d.Feed(scene(rng, 80, 10+i*6, 40, 15)).Motion {
			hits++
		}
	}
	if hits < 15 {
		t.Fatalf("moving object detected in only %d/20 frames", hits)
	}
}

func TestSingleFrameFlickerIgnored(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	d := New(Config{Width: W, Height: H, Sensitivity: 5})
	for i := 0; i < 20; i++ {
		d.Feed(scene(rng, 80, 0, 0, 0))
	}
	if d.Feed(scene(rng, 80, 50, 50, 20)).Motion {
		t.Fatal("single-frame change reported as motion")
	}
	if d.Feed(scene(rng, 80, 0, 0, 0)).Motion {
		t.Fatal("motion after flicker")
	}
}

func TestLightSwitchIsNotMotion(t *testing.T) {
	rng := rand.New(rand.NewSource(4))
	d := New(Config{Width: W, Height: H, Sensitivity: 8})
	for i := 0; i < 20; i++ {
		d.Feed(scene(rng, 60, 0, 0, 0))
	}
	r := d.Feed(scene(rng, 160, 0, 0, 0)) // 开灯
	if !r.Lighting || r.Motion {
		t.Fatalf("light switch: %+v", r)
	}
	for i := 0; i < 10; i++ {
		if d.Feed(scene(rng, 160, 0, 0, 0)).Motion {
			t.Fatalf("motion %d frames after light switch", i)
		}
	}
}

// yuv 把灰度帧补上色度平面：sat 为每个色度像素偏离 128 的量（0 表示黑白的红外画面）。
func yuv(gray []byte, sat byte) []byte {
	cn := (W / 2) * (H / 2)
	f := append(gray, make([]byte, 2*cn)...)
	for i := W * H; i < len(f); i++ {
		f[i] = 128 + sat
	}
	return f
}

// 开灯后自动曝光要 1～3 秒才稳定（docs/08 §6.1）：先是一帧过曝，然后亮度逐渐回落，每帧的变化都低于光照突变的阈值。
func TestExposureSettlingAfterLightSwitch(t *testing.T) {
	rng := rand.New(rand.NewSource(8))
	d := New(Config{Width: W, Height: H, Sensitivity: 8})
	for i := 0; i < 20; i++ {
		d.Feed(scene(rng, 60, 0, 0, 0))
	}
	if r := d.Feed(scene(rng, 200, 0, 0, 0)); !r.Lighting {
		t.Fatalf("overexposed frame: %+v", r)
	}
	for i, base := range []byte{180, 160, 145, 132, 122, 116, 112, 110, 110, 110} {
		// 曝光回落时画面各处变化不均匀：一半画面多降一些
		f := scene(rng, base, 0, 0, 0)
		for j := 0; j < W*H/2; j++ {
			f[j] -= byte(i % 3 * 8)
		}
		if r := d.Feed(f); r.Motion {
			t.Fatalf("motion %d frames after light switch, score %.3f", i+1, r.Score)
		}
	}
	// 稳定期结束后，有人走过仍能检出
	for i := 0; i < 20; i++ {
		d.Feed(scene(rng, 110, 0, 0, 0))
	}
	hits := 0
	for i := 0; i < 10; i++ {
		if d.Feed(scene(rng, 110, 10+i*8, 30, 18)).Motion {
			hits++
		}
	}
	if hits < 7 {
		t.Fatalf("object after settling detected in %d/10 frames", hits)
	}
}

// 摄像头在红外和彩色之间切换时，亮度变化可能不大，但画面从黑白变成彩色，按光照突变处理。
func TestInfraredSwitchIsNotMotion(t *testing.T) {
	rng := rand.New(rand.NewSource(9))
	d := New(Config{Width: W, Height: H, Sensitivity: 8})
	for i := 0; i < 20; i++ {
		d.Feed(yuv(scene(rng, 100, 0, 0, 0), 1)) // 红外
	}
	// 切换到彩色：亮度分布有变化（一部分画面变暗 20），但整帧平均亮度变化小于光照突变的阈值
	color := func() []byte {
		f := scene(rng, 100, 0, 0, 0)
		for j := 0; j < W*H/3; j++ {
			f[j] -= 20
		}
		return yuv(f, 5)
	}
	if r := d.Feed(color()); !r.Lighting || r.Motion {
		t.Fatalf("infrared to color: %+v", r)
	}
	for i := 0; i < 30; i++ {
		if r := d.Feed(color()); r.Motion {
			t.Fatalf("motion %d frames after infrared switch", i+1)
		}
	}
	// 保持彩色时有人走过仍能检出
	hits := 0
	for i := 0; i < 10; i++ {
		f := color()
		for yy := 30; yy < 48; yy++ {
			for xx := 10 + i*8; xx < 28+i*8; xx++ {
				f[yy*W+xx] = 230
			}
		}
		if d.Feed(f).Motion {
			hits++
		}
	}
	if hits < 7 {
		t.Fatalf("object in color mode detected in %d/10 frames", hits)
	}
}

func TestGradualBrightnessChangeIsNotMotion(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	d := New(Config{Width: W, Height: H, Sensitivity: 8})
	for i := 0; i < 20; i++ {
		d.Feed(scene(rng, 60, 0, 0, 0))
	}
	// 灯光渐亮或自动曝光：每帧整体变亮 6 个灰度级，持续 12 帧
	for i := 1; i <= 12; i++ {
		if r := d.Feed(scene(rng, byte(60+6*i), 0, 0, 0)); r.Motion {
			t.Fatalf("brightness ramp step %d reported as motion, score %.3f", i, r.Score)
		}
	}
	// 亮度变化过程中有人走过，仍然要能检出
	hits := 0
	for i := 0; i < 10; i++ {
		if d.Feed(scene(rng, byte(132+2*i), 10+i*8, 30, 18)).Motion {
			hits++
		}
	}
	if hits < 7 {
		t.Fatalf("object during brightness drift detected in %d/10 frames", hits)
	}
}

func TestMaskSuppressesRegion(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	mask := make([]bool, W*H)
	for y := 30; y < 70; y++ {
		for x := 0; x < W; x++ {
			mask[y*W+x] = true // 屏蔽中间一条（例如马路）
		}
	}
	d := New(Config{Width: W, Height: H, Sensitivity: 10, Mask: mask})
	for i := 0; i < 20; i++ {
		d.Feed(scene(rng, 80, 0, 0, 0))
	}
	for i := 0; i < 20; i++ {
		if d.Feed(scene(rng, 80, 10+i*6, 40, 20)).Motion {
			t.Fatalf("motion inside masked region at frame %d", i)
		}
	}
}

func TestTrackerMergesAndCloses(t *testing.T) {
	var opened, ended []Event
	tr := Tracker{Quiet: 10 * time.Second, Delay: 500 * time.Millisecond,
		OnOpen: func(e Event) { opened = append(opened, e) }, OnEnd: func(e Event) { ended = append(ended, e) }}
	base := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	at := func(s float64) time.Time { return base.Add(time.Duration(s * float64(time.Second))) }

	tr.Observe(at(1), Result{Motion: true, Score: 0.1})
	tr.Observe(at(3), Result{Motion: true, Score: 0.3})
	tr.Observe(at(8), Result{})                         // 静止 5 秒，片段继续
	tr.Observe(at(9), Result{Motion: true, Score: 0.2}) // 10 秒内再次移动，并入同一片段
	tr.Observe(at(20), Result{})                        // 静止 11 秒，片段结束
	tr.Observe(at(30), Result{Motion: true, Score: 0.05})
	tr.Flush()

	if len(opened) != 2 || len(ended) != 2 {
		t.Fatalf("opened %d ended %d", len(opened), len(ended))
	}
	e := ended[0]
	if !e.Start.Equal(at(0.5)) || !e.End.Equal(at(8.5)) || e.Peak != 0.3 {
		t.Fatalf("first event %+v", e)
	}
}

func BenchmarkFeed(b *testing.B) {
	rng := rand.New(rand.NewSource(6))
	d := New(Config{Width: W, Height: H, Sensitivity: 5})
	frames := [][]byte{scene(rng, 80, 0, 0, 0), scene(rng, 80, 40, 40, 15)}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.Feed(frames[i%2])
	}
}
