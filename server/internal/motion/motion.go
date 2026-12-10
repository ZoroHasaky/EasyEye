// Package motion 基于帧差检测画面变化（docs/03 §7.2）。输入是 ffmpeg 输出的低分辨率灰度帧。
package motion

import (
	"image"
	"time"
)

// Config 是一路摄像头的侦测参数。
type Config struct {
	Width, Height int
	// Sensitivity 取 1～10，越大越灵敏：像素阈值越低、最小面积越小。
	Sensitivity int
	// Mask 中为 true 的像素不参与检测（屏蔽区域，已栅格化为帧尺寸）。可以为 nil。
	Mask []bool
	// MinStreak 是判定为移动所需的连续变化帧数，默认 2。只解码关键帧时设为 1。
	MinStreak int
}

// Result 是对一帧的判定。
type Result struct {
	Score    float64         // 变化像素占可检测区域的比例
	Motion   bool            // 本帧判定为有移动（已满足连续帧要求）
	Lighting bool            // 本帧被判为光照突变（开关灯、红外切换），背景已重置
	Box      image.Rectangle // 变化像素的外接矩形（帧坐标），没有变化时为空
}

// Detector 维护背景模型并逐帧判定。不是并发安全的，每路摄像头一个。
type Detector struct {
	cfg       Config
	bg        []float32
	diff      []bool
	dil       []bool
	area      int
	threshold float32
	minArea   float64
	alpha     float32
	streak    int
	minStreak int
	frames    int
}

const (
	lightingRatio = 0.5  // 单帧变化超过一半像素，视为光照突变
	lightingMean  = 25.0 // 或者整帧平均亮度变化超过 25 个灰度级
	defaultStreak = 2    // 默认连续 2 帧以上才算移动
	warmupFrames  = 5    // 启动后前几帧只用来建立背景
)

func New(cfg Config) *Detector {
	n := cfg.Width * cfg.Height
	s := min(max(cfg.Sensitivity, 1), 10)
	d := &Detector{
		cfg: cfg, bg: make([]float32, n), diff: make([]bool, n), dil: make([]bool, n),
		// 灵敏度 1 → 阈值 40、最小面积 2%；灵敏度 10 → 阈值 15、最小面积 0.3%
		threshold: float32(40 - (s-1)*25/9),
		minArea:   0.02 - float64(s-1)*0.017/9,
		alpha:     0.05,
		minStreak: cfg.MinStreak,
	}
	if d.minStreak <= 0 {
		d.minStreak = defaultStreak
	}
	for i := 0; i < n; i++ {
		if cfg.Mask == nil || !cfg.Mask[i] {
			d.area++
		}
	}
	return d
}

// Debug 返回当前背景和最近一帧的变化掩码，用于排查误报。
func (d *Detector) Debug() (background []float32, changed []bool) { return d.bg, d.dil }

// Feed 处理一帧灰度图（长度为 Width*Height）。
func (d *Detector) Feed(frame []byte) Result {
	w, h := d.cfg.Width, d.cfg.Height
	n := w * h
	if len(frame) < n || d.area == 0 {
		return Result{}
	}
	d.frames++
	if d.frames == 1 {
		for i := 0; i < n; i++ {
			d.bg[i] = float32(frame[i])
		}
		return Result{}
	}

	// 先扣除整帧平均亮度的变化。真实摄像头的自动曝光会让整帧同时变亮或变暗，
	// 叠加压缩噪声后形成满屏零散的变化像素，被误判为移动（M0-5 在 TP-Link 摄像头上观察到）
	var meanDelta float64
	for i := 0; i < n; i++ {
		meanDelta += float64(float32(frame[i]) - d.bg[i])
	}
	meanDelta /= float64(n)
	shift := float32(meanDelta)

	var changed int
	for i := 0; i < n; i++ {
		delta := float32(frame[i]) - d.bg[i] - shift
		if delta < 0 {
			delta = -delta
		}
		d.diff[i] = delta > d.threshold && (d.cfg.Mask == nil || !d.cfg.Mask[i])
	}

	// 3×3 膨胀，把零散的变化像素连成块，减少噪点影响
	var box image.Rectangle
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			on := false
			for dy := -1; dy <= 1 && !on; dy++ {
				yy := y + dy
				if yy < 0 || yy >= h {
					continue
				}
				for dx := -1; dx <= 1; dx++ {
					xx := x + dx
					if xx >= 0 && xx < w && d.diff[yy*w+xx] {
						on = true
						break
					}
				}
			}
			on = on && (d.cfg.Mask == nil || !d.cfg.Mask[i])
			d.dil[i] = on
			if on {
				changed++
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	score := float64(changed) / float64(d.area)

	if d.frames <= warmupFrames {
		d.update(frame, 0.5)
		return Result{Score: score, Box: box}
	}
	if score > lightingRatio || meanDelta > lightingMean || meanDelta < -lightingMean {
		// 整帧变化：用当前帧重置背景，不算移动
		for i := 0; i < n; i++ {
			d.bg[i] = float32(frame[i])
		}
		d.streak = 0
		return Result{Score: score, Lighting: true, Box: box}
	}
	d.update(frame, d.alpha)
	if score >= d.minArea {
		d.streak++
	} else {
		d.streak = 0
	}
	return Result{Score: score, Motion: d.streak >= d.minStreak, Box: box}
}

func (d *Detector) update(frame []byte, alpha float32) {
	for i := range d.bg {
		d.bg[i] += alpha * (float32(frame[i]) - d.bg[i])
	}
}

// Event 是一个移动片段。
type Event struct {
	Start, End time.Time
	Peak       float64
}

// Tracker 把逐帧结果合并为移动片段：连续 Quiet 时间没有移动就结束片段（docs/03 §7.3）。
type Tracker struct {
	Quiet  time.Duration // 默认 10 秒
	Delay  time.Duration // 帧时间比实际画面晚的量，记录时减去
	OnOpen func(Event)
	OnEnd  func(Event)

	cur      *Event
	lastSeen time.Time
}

// Observe 处理一帧的结果，at 是该帧到达的时间。
func (t *Tracker) Observe(at time.Time, r Result) {
	if t.Quiet == 0 {
		t.Quiet = 10 * time.Second
	}
	at = at.Add(-t.Delay)
	if r.Motion {
		if t.cur == nil {
			t.cur = &Event{Start: at, End: at, Peak: r.Score}
			if t.OnOpen != nil {
				t.OnOpen(*t.cur)
			}
		}
		t.cur.End = at
		t.cur.Peak = max(t.cur.Peak, r.Score)
		t.lastSeen = at
		return
	}
	if t.cur != nil && at.Sub(t.lastSeen) >= t.Quiet {
		t.close()
	}
}

// Flush 结束进行中的片段（例如摄像头断开时）。
func (t *Tracker) Flush() {
	if t.cur != nil {
		t.close()
	}
}

func (t *Tracker) close() {
	ev := *t.cur
	t.cur = nil
	if t.OnEnd != nil {
		t.OnEnd(ev)
	}
}
