package motion

import (
	"fmt"
	"strings"
)

// 侦测帧的尺寸（docs/03 §7.1）。不论摄像头的宽高比都缩放到 178×100：拉伸不影响帧差，屏蔽区域是归一化坐标。
const (
	Width  = 178
	Height = 100
	// FrameSize 是一帧 yuv420p 的字节数：亮度平面在前，后面是两个 89×50 的色度平面
	FrameSize = Width*Height + 2*(Width/2)*(Height/2)
	// FPS 是有子码流时的侦测帧率
	FPS = 5
)

// DecodeArgs 返回解码侦测帧的 ffmpeg 参数，帧输出到标准输出。input 是 RTSP 地址或者本地文件（评估工具）。
// keyOnly 时只解码关键帧：用于没有子码流、只能读主码流的摄像头。
func DecodeArgs(input string, keyOnly bool) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostats", "-threads", "1"}
	if strings.HasPrefix(input, "rtsp://") || strings.HasPrefix(input, "rtsps://") {
		args = append(args, "-rtsp_transport", "tcp")
	}
	// 输出带色度的画面：红外画面的饱和度接近 0，用来识别红外和彩色模式的切换（docs/08 §6.1）
	vf := fmt.Sprintf("fps=%d,scale=%d:%d:flags=area,format=yuv420p", FPS, Width, Height)
	var out []string
	if keyOnly {
		// 只解码关键帧时不能再用 fps 滤镜，否则会重复输出同一帧；输出端也要关闭恒定帧率，
		// 否则 rawvideo 按原帧率补齐，同一个关键帧被重复输出几十次（docs/03 §7.1）
		args = append(args, "-skip_frame", "nokey")
		vf = fmt.Sprintf("scale=%d:%d:flags=area,format=yuv420p", Width, Height)
		out = []string{"-fps_mode", "passthrough"}
	}
	args = append(args, "-i", input, "-an", "-sn", "-dn", "-vf", vf)
	args = append(args, out...)
	return append(args, "-f", "rawvideo", "pipe:1")
}
