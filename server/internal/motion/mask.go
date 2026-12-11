package motion

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Point 是归一化坐标：0～1，原点在画面左上角。
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Polygon 是一个屏蔽区域（docs/03 §7.2）。
type Polygon []Point

const (
	MaxMasks        = 16
	MaxMaskVertices = 32
)

// ParseMasks 解析 cameras.motion_masks，内容损坏时返回空。
func ParseMasks(raw string) []Polygon {
	var m []Polygon
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	return m
}

// ValidateMasks 检查屏蔽区域：最多 16 个多边形，每个 3～32 个顶点，坐标在 0～1 之间。
func ValidateMasks(masks []Polygon) error {
	if len(masks) > MaxMasks {
		return fmt.Errorf("at most %d masks", MaxMasks)
	}
	for i, p := range masks {
		if len(p) < 3 || len(p) > MaxMaskVertices {
			return fmt.Errorf("mask %d: want 3-%d points, got %d", i, MaxMaskVertices, len(p))
		}
		for _, pt := range p {
			if !(pt.X >= 0 && pt.X <= 1 && pt.Y >= 0 && pt.Y <= 1) {
				return errors.New("mask coordinates must be between 0 and 1")
			}
		}
	}
	return nil
}

// Rasterize 把屏蔽区域栅格化为 w×h 的掩码：像素中心落在任一多边形内的为 true。没有屏蔽区域时返回 nil。
func Rasterize(masks []Polygon, w, h int) []bool {
	if len(masks) == 0 {
		return nil
	}
	out := make([]bool, w*h)
	for y := 0; y < h; y++ {
		py := (float64(y) + 0.5) / float64(h)
		for x := 0; x < w; x++ {
			px := (float64(x) + 0.5) / float64(w)
			for _, p := range masks {
				if p.contains(px, py) {
					out[y*w+x] = true
					break
				}
			}
		}
	}
	return out
}

// contains 用射线法判断点是否在多边形内。
func (p Polygon) contains(x, y float64) bool {
	in := false
	for i, j := 0, len(p)-1; i < len(p); j, i = i, i+1 {
		a, b := p[i], p[j]
		if (a.Y > y) != (b.Y > y) && x < (b.X-a.X)*(y-a.Y)/(b.Y-a.Y)+a.X {
			in = !in
		}
	}
	return in
}
