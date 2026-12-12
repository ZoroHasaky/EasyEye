// Package engine 托管 MediaMTX：生成配置、启动子进程、按数据库同步路径、音频中继、状态采集（docs/03 §1、§2）。
package engine

import (
	"fmt"
	"strconv"
	"strings"

	"easyeye/internal/camera"
	"easyeye/internal/mtx"
)

// 路径命名（docs/03 §2.2）
func MainPath(id int64) string   { return fmt.Sprintf("cam_%d_main", id) }
func SubPath(id int64) string    { return fmt.Sprintf("cam_%d_sub", id) }
func SourcePath(id int64) string { return fmt.Sprintf("cam_%d_main_src", id) }

// CameraOfPath 从 MediaMTX 路径（cam_<ID>_main、cam_<ID>_sub）中取出摄像头 ID。
func CameraOfPath(path string) (int64, bool) {
	rest, ok := strings.CutPrefix(path, "cam_")
	if !ok {
		return 0, false
	}
	num, _, ok := strings.Cut(rest, "_")
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(num, 10, 64)
	return id, err == nil && id > 0
}

// relayMode 决定主码流是否经过 ffmpeg 中继（docs/02 §5.2）。
type relayMode int

const (
	relayNone      relayMode = iota // MediaMTX 直接拉流
	relayTranscode                  // 音频转 Opus
	relayStripped                   // 去掉音频：关闭了“录制声音”
)

// cameraSpec 是生成路径所需的摄像头信息。source 带账号密码。
type cameraSpec struct {
	id         int64
	mainSource string
	subSource  string
	record     bool
	// recordAudio 为 false 时，中继去掉音轨，录像和主码流预览都没有声音
	recordAudio bool
	// audio 是主码流的音频编码：来自连接测试，或者 MediaMTX 拉到流之后观察到的。空字符串表示还不知道
	audio string
	// noAudio 表示确认没有音轨
	noAudio bool
	// motionOn 表示开启了移动侦测，motion 是侦测设置
	motionOn bool
	motion   motionConf
	// onvif 是 ONVIF 截图需要的连接信息，不是通过 ONVIF 添加的摄像头为空
	onvif onvifConf
}

type onvifConf struct {
	host     string
	port     int
	username string
	password string
}

// mode 判断主码流的处理方式。音频编码不确定时先直接拉流，拉到流后根据实际音轨再调整；
// 但关闭了“录制声音”时直接去掉音轨，不先录进去几秒声音。
func (c cameraSpec) mode() relayMode {
	switch {
	case c.noAudio:
		return relayNone
	case !c.recordAudio:
		return relayStripped
	case c.audio == "" || c.audio == "Opus":
		return relayNone
	default:
		return relayTranscode
	}
}

// desiredPaths 返回 MediaMTX 中应该存在的路径。
func desiredPaths(cams []cameraSpec) map[string]mtx.Path {
	yes, no := true, false
	paths := map[string]mtx.Path{}
	for _, c := range cams {
		record := &no
		if c.record {
			record = &yes
		}
		if c.mode() == relayNone {
			paths[MainPath(c.id)] = mtx.Path{Source: c.mainSource, RTSPTransport: "tcp", Record: record}
		} else {
			// 主码流由中继推送；原始流只给中继读，不录像
			paths[SourcePath(c.id)] = mtx.Path{Source: c.mainSource, RTSPTransport: "tcp", Record: &no}
			paths[MainPath(c.id)] = mtx.Path{Source: "publisher", Record: record}
		}
		if c.subSource != "" {
			paths[SubPath(c.id)] = mtx.Path{Source: c.subSource, RTSPTransport: "tcp", Record: &no}
		}
	}
	return paths
}

// audioCodec 把连接测试的编码名换成 MediaMTX 的叫法，便于和观察到的音轨比较。
func audioCodec(info camera.StoredInfo) (codec string, known, none bool) {
	if info.Main == nil {
		return "", false, false
	}
	if info.Main.Audio == nil {
		return "", true, true
	}
	switch info.Main.Audio.Codec {
	case "AAC":
		return "MPEG-4 Audio", true, false
	case "G711A", "G711U":
		return "G711", true, false
	case "MP3":
		return "MPEG-1/2 Audio", true, false
	}
	return info.Main.Audio.Codec, true, false
}

// mtxAudioCodecs 是 MediaMTX 路径状态中音频轨的编码名（v1.22.1 api/openapi.yaml 的 PathTrackCodec）。
var mtxAudioCodecs = map[string]bool{
	"Opus": true, "FLAC": true, "Vorbis": true, "MPEG-4 Audio": true, "MPEG-4 Audio LATM": true,
	"MPEG-1/2 Audio": true, "AC3": true, "Speex": true, "G726": true, "G722": true, "G711": true, "LPCM": true,
}
