package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"easyeye/internal/recording"
)

type segmentInfo struct {
	path     string
	start    time.Time
	duration time.Duration
	file     *recording.File
}

// segments 列出每个路径的录像文件，以及相邻文件之间的空隙（M0-2 断线缺口测量）。
func segments(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: easyeye-lab segments <recordings dir>")
	}
	root := args[0]
	byPath := map[string][]segmentInfo{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".mp4") {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		parts := strings.Split(filepath.ToSlash(rel), "/") // cam_1_main/2026-12-10/15-40-12-123456_+0800.mp4
		if len(parts) != 3 {
			return nil
		}
		start, err := parseSegmentName(parts[1], parts[2])
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		f, err := recording.ParseFile(p)
		if err != nil {
			fmt.Printf("%s: parse error: %v\n", rel, err)
			return nil
		}
		byPath[parts[0]] = append(byPath[parts[0]], segmentInfo{path: rel, start: start, duration: f.Duration(), file: f})
		return nil
	})
	if err != nil {
		return err
	}
	names := make([]string, 0, len(byPath))
	for n := range byPath {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		segs := byPath[n]
		sort.Slice(segs, func(i, j int) bool { return segs[i].start.Before(segs[j].start) })
		fmt.Printf("== %s (%d files)\n", n, len(segs))
		var maxGap time.Duration
		for i, s := range segs {
			gap := ""
			if i > 0 {
				prev := segs[i-1]
				g := s.start.Sub(prev.start.Add(prev.duration))
				gap = fmt.Sprintf("gap %+.3fs", g.Seconds())
				maxGap = max(maxGap, g)
			}
			codecs := []string{}
			for _, t := range s.file.Tracks {
				codecs = append(codecs, t.Codec)
			}
			fmt.Printf("  %s  %s  dur %8.3fs  parts %3d  gop %s  %s  %s%s\n", s.start.Format("15:04:05.000"),
				strings.Join(codecs, "+"), s.duration.Seconds(), len(s.file.Parts), gopOf(s.file),
				filepath.Base(s.path), gap, truncatedMark(s.file))
		}
		fmt.Printf("  max gap %.3fs\n", maxGap.Seconds())
	}
	return nil
}

func truncatedMark(f *recording.File) string {
	if f.Truncated {
		return "  [truncated]"
	}
	return ""
}

// gopOf 返回关键帧间隔（秒）的最小值和最大值。
func gopOf(f *recording.File) string {
	v, ok := f.Video()
	if !ok || v.Timescale == 0 {
		return "-"
	}
	var keys []uint64
	for _, p := range f.Parts {
		for _, s := range p.Samples {
			if s.Track == v.ID && s.Sync {
				keys = append(keys, s.DTS)
			}
		}
	}
	if len(keys) < 2 {
		return fmt.Sprintf("%d key", len(keys))
	}
	lo, hi := ^uint64(0), uint64(0)
	for i := 1; i < len(keys); i++ {
		d := keys[i] - keys[i-1]
		lo, hi = min(lo, d), max(hi, d)
	}
	ts := float64(v.Timescale)
	return fmt.Sprintf("%.2f-%.2fs", float64(lo)/ts, float64(hi)/ts)
}

// parseSegmentName 解析 MediaMTX 按 %Y-%m-%d/%H-%M-%S-%f_%z 生成的文件名。
func parseSegmentName(day, file string) (time.Time, error) {
	name := strings.TrimSuffix(file, ".mp4")
	clock, zone, ok := strings.Cut(name, "_")
	if !ok {
		return time.Time{}, fmt.Errorf("unexpected name %q", file)
	}
	f := strings.Split(clock, "-")
	if len(f) != 4 {
		return time.Time{}, fmt.Errorf("unexpected name %q", file)
	}
	n := make([]int, 4)
	for i, s := range f {
		v, err := strconv.Atoi(s)
		if err != nil {
			return time.Time{}, fmt.Errorf("unexpected name %q", file)
		}
		n[i] = v
	}
	loc, err := time.Parse("-0700", zone)
	if err != nil {
		return time.Time{}, err
	}
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		return time.Time{}, err
	}
	return time.Date(d.Year(), d.Month(), d.Day(), n[0], n[1], n[2], n[3]*1000, loc.Location()), nil
}
