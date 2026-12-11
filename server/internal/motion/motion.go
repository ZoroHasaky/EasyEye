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
	// SettleFrames 是光照突变后的稳定期帧数，期间只更新背景、不报移动。默认 4 秒的侦测帧（20 帧）；
	// 只解码关键帧时按关键帧间隔换算
	SettleFrames int
}

// Result 是对一帧的判定。
type Result struct {
	Score    float64         // 变化像素占可检测区域的比例
	Motion   bool            // 本帧判定为有移动（已满足连续帧要求）
	Lighting bool            // 本帧被判为光照突变（开关灯、红外切换），背景已重置
	Settling bool            // 处于光照突变后的稳定期，不判定移动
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
	settle    int  // 稳定期帧数
	settling  int  // 稳定期剩余帧数
	infrared  bool // 当前是红外（黑白）画面
	chromaOK  bool // 已经根据色度确定过 infrared
}

const (
	lightingRatio = 0.5  // 单帧变化超过一半像素，视为光照突变
	lightingMean  = 25.0 // 或者整帧平均亮度变化超过 25 个灰度级
	defaultStreak = 2    // 默认连续 2 帧以上才算移动
	warmupFrames  = 5    // 启动后前几帧只用来建立背景
	defaultSettle = 4 * FPS
	// 饱和度取色度平面 |U-128|+|V-128| 的平均值。TP-Link 样例中红外画面为 2.0（压缩误差），
	// 彩色画面为 4.7～10（docs/08 §6.1）。两个阈值之间不改变状态，避免在临界值附近反复切换
	irEnter = 3.0
	irLeave = 4.5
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
	d.settle = cfg.SettleFrames
	if d.settle <= 0 {
		d.settle = defaultSettle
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

// Feed 处理一帧。frame 是灰度图（长度为 Width*Height），或者 yuv420p 图（亮度平面后面跟两个色度平面，
// 长度 Width*Height*3/2）。有色度时用饱和度识别红外和彩色模式的切换。
func (d *Detector) Feed(frame []byte) Result {
	w, h := d.cfg.Width, d.cfg.Height
	n := w * h
	if len(frame) < n || d.area == 0 {
		return Result{}
	}
	d.frames++
	irSwitch := d.chroma(frame)
	if d.frames == 1 {
		d.reset(frame)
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
		d.update(frame, 0.5, shift)
		return Result{Score: score, Box: box}
	}
	if irSwitch || score > lightingRatio || meanDelta > lightingMean || meanDelta < -lightingMean {
		// 整帧变化：用当前帧重置背景，不算移动。开关灯后自动曝光要 1～3 秒才稳定，几秒后摄像头还可能切换红外，
		// 这些后续帧的变化低于上面的阈值，又与刚重置的背景不同，所以之后一段时间都不判定移动（docs/08 §6.1）
		d.reset(frame)
		d.settling = d.settle
		return Result{Score: score, Lighting: true, Box: box}
	}
	if d.settling > 0 {
		d.settling--
		d.reset(frame)
		return Result{Score: score, Settling: true, Box: box}
	}
	d.update(frame, d.alpha, shift)
	if score >= d.minArea {
		d.streak++
	} else {
		d.streak = 0
	}
	return Result{Score: score, Motion: d.streak >= d.minStreak, Box: box}
}

// reset 用当前帧作为背景。
func (d *Detector) reset(frame []byte) {
	for i := range d.bg {
		d.bg[i] = float32(frame[i])
	}
	d.streak = 0
}

// chroma 根据色度平面更新红外状态，返回是否刚发生了红外和彩色模式的切换。没有色度平面时返回 false。
func (d *Detector) chroma(frame []byte) bool {
	n := d.cfg.Width * d.cfg.Height
	cn := (d.cfg.Width / 2) * (d.cfg.Height / 2)
	if len(frame) < n+2*cn {
		return false
	}
	u, v := frame[n:n+cn], frame[n+cn:n+2*cn]
	var sum int
	for i := 0; i < cn; i++ {
		du, dv := int(u[i])-128, int(v[i])-128
		sum += max(du, -du) + max(dv, -dv)
	}
	sat := float64(sum) / float64(cn)
	ir := d.infrared
	switch {
	case sat < irEnter:
		ir = true
	case sat > irLeave:
		ir = false
	}
	if !d.chromaOK {
		d.chromaOK, d.infrared = true, ir
		return false
	}
	switched := ir != d.infrared
	d.infrared = ir
	return switched
}

// update 按指数滑动平均更新背景。整帧亮度变化 shift 直接加到背景上：灯光渐亮、自动曝光这类缓慢变化时，
// 背景的平均亮度跟上画面，不会因为滑动平均滞后而累积成“亮度突变”，触发光照突变后的稳定期。
func (d *Detector) update(frame []byte, alpha, shift float32) {
	for i := range d.bg {
		bg := d.bg[i] + shift
		d.bg[i] = bg + alpha*(float32(frame[i])-bg)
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
