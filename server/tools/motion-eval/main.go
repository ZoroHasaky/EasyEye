// motion-eval 用与线上相同的侦测代码处理样例视频，对照人工标注计算召回率和每小时误报次数（docs/03 §7.4）。
//
//	go run ./tools/motion-eval -labels labels.json [-sensitivity 5] [-v] video.mp4
//
// labels.json：
//
//	{"start": "2026-12-10T23:18:33.808+08:00", "motion": [{"from": "2026-12-10T23:29:36+08:00", "to": "2026-12-10T23:29:52+08:00"}]}
//
// start 是视频第一帧的时间，省略时从 MediaMTX 录像文件名中取；motion 是人工确认有移动的时间段。
// 侦测到的片段与任一标注段重叠，算作检出；不与任何标注段重叠的片段算误报。
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"easyeye/internal/motion"
)

type span struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type labels struct {
	Start  time.Time `json:"start"`
	Motion []span    `json:"motion"`
}

func main() {
	labelsPath := flag.String("labels", "", "人工标注文件（JSON）")
	sensitivity := flag.Int("sensitivity", 5, "灵敏度 1～10")
	ffmpeg := flag.String("ffmpeg", "ffmpeg", "ffmpeg 可执行文件")
	verbose := flag.Bool("v", false, "输出每个片段和光照突变")
	flag.Var(&traceSpan, "trace", "逐帧输出这段时间（例如 23:27:40-23:28:00）的变化比例、平均亮度和饱和度")
	flag.Parse()
	if flag.NArg() != 1 || *labelsPath == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(flag.Arg(0), *labelsPath, *ffmpeg, *sensitivity, *verbose); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(video, labelsPath, ffmpeg string, sensitivity int, verbose bool) error {
	var lb labels
	raw, err := os.ReadFile(labelsPath)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &lb); err != nil {
		return fmt.Errorf("%s: %w", labelsPath, err)
	}
	if lb.Start.IsZero() {
		if lb.Start, err = startFromName(video); err != nil {
			return err
		}
	}

	// 按子码流的方式解码（5 fps），帧时间按帧序号推算
	cmd := exec.Command(ffmpeg, motion.DecodeArgs(video, false)...)
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	det := motion.New(motion.Config{Width: motion.Width, Height: motion.Height, Sensitivity: sensitivity})
	var events []motion.Event
	tr := &motion.Tracker{OnEnd: func(e motion.Event) { events = append(events, e) }}
	r := bufio.NewReaderSize(out, 4*motion.FrameSize)
	frame := make([]byte, motion.FrameSize)
	var n, lighting int
	started := time.Now()
	for {
		if _, err := io.ReadFull(r, frame); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return err
		}
		at := lb.Start.Add(time.Duration(n) * time.Second / motion.FPS)
		n++
		res := det.Feed(frame)
		if res.Lighting {
			lighting++
			if verbose {
				fmt.Printf("lighting  %s  score %.3f\n", at.Format("15:04:05.0"), res.Score)
			}
		}
		if traceSpan.contains(at) {
			y, sat := frameStats(frame)
			fmt.Printf("frame     %s  score %.3f  y %5.1f  sat %5.2f  motion %-5v  lighting %-5v  settling %v\n",
				at.Format("15:04:05.0"), res.Score, y, sat, res.Motion, res.Lighting, res.Settling)
		}
		tr.Observe(at, res)
	}
	tr.Flush()
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("ffmpeg: %w", err)
	}

	hit := make([]bool, len(lb.Motion))
	var falsePos int
	for _, e := range events {
		matched := false
		for i, s := range lb.Motion {
			if e.Start.Before(s.To) && s.From.Before(e.End.Add(time.Second)) {
				hit[i], matched = true, true
			}
		}
		if !matched {
			falsePos++
		}
		if verbose {
			tag := "FALSE"
			if matched {
				tag = "ok"
			}
			fmt.Printf("event     %s - %s  peak %.3f  %s\n", e.Start.Format("15:04:05.0"), e.End.Format("15:04:05.0"), e.Peak, tag)
		}
	}
	var recalled int
	for i, h := range hit {
		if h {
			recalled++
		} else if verbose {
			fmt.Printf("missed    %s - %s\n", lb.Motion[i].From.Format("15:04:05"), lb.Motion[i].To.Format("15:04:05"))
		}
	}
	dur := time.Duration(n) * time.Second / motion.FPS
	fmt.Printf("%s: %d frames (%s), %d lighting resets, %d events\n", filepath.Base(video), n, dur.Round(time.Second), lighting, len(events))
	fmt.Printf("recall %d/%d, false positives %d (%.1f per hour), processed in %s\n",
		recalled, len(lb.Motion), falsePos, float64(falsePos)/dur.Hours(), time.Since(started).Round(time.Second))
	return nil
}

var recName = regexp.MustCompile(`(\d{2})-(\d{2})-(\d{2})-(\d{6})_(Z|[+-]\d{4})\.mp4$`)

// startFromName 从 MediaMTX 的录像文件名（…/2026-12-10/23-18-33-808441_+0800.mp4）取开始时间。
func startFromName(video string) (time.Time, error) {
	abs, _ := filepath.Abs(video)
	m := recName.FindStringSubmatch(filepath.Base(abs))
	day := filepath.Base(filepath.Dir(abs))
	if m == nil {
		return time.Time{}, fmt.Errorf("%s: start time unknown, set \"start\" in the labels file", video)
	}
	t, err := time.Parse("2006-01-02 15-04-05.000000Z0700", fmt.Sprintf("%s %s-%s-%s.%s%s", day, m[1], m[2], m[3], m[4], m[5]))
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: start time unknown (%v), set \"start\" in the labels file", video, err)
	}
	return t, nil
}

// clockSpan 是 -trace 的时间段，只比较时分秒。
type clockSpan struct{ from, to string }

func (c *clockSpan) String() string { return c.from + "-" + c.to }

func (c *clockSpan) Set(v string) error {
	if _, err := fmt.Sscanf(strings.Replace(v, "-", " ", 1), "%s %s", &c.from, &c.to); err != nil {
		return fmt.Errorf("want HH:MM:SS-HH:MM:SS: %w", err)
	}
	return nil
}

func (c *clockSpan) contains(t time.Time) bool {
	s := t.Format("15:04:05")
	return c.from != "" && s >= c.from && s <= c.to
}

var traceSpan clockSpan

// frameStats 返回一帧 yuv420p 的平均亮度和平均饱和度（与 motion.Detector 的算法相同）。
func frameStats(f []byte) (y, sat float64) {
	n, cn := motion.Width*motion.Height, (motion.Width/2)*(motion.Height/2)
	for _, b := range f[:n] {
		y += float64(b)
	}
	for i := 0; i < cn; i++ {
		du, dv := int(f[n+i])-128, int(f[n+cn+i])-128
		sat += float64(max(du, -du) + max(dv, -dv))
	}
	return y / float64(n), sat / float64(cn)
}
