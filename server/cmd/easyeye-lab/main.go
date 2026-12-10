// Command easyeye-lab 是 M0 技术验证用的实验台（docs/06 §2），不属于正式产品。
//
//	easyeye-lab serve -config ../dev/lab.json   启动 MediaMTX、鉴权、钩子、音频中继和测试页面
//	easyeye-lab hook <事件>                      由 MediaMTX 调用，把事件转给实验台
//	easyeye-lab segments <录像目录>               列出录像文件、时长和文件之间的空隙
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: easyeye-lab serve|hook|segments ...")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		cfg := fs.String("config", "../dev/lab.json", "lab config")
		_ = fs.Parse(os.Args[2:])
		err = serve(*cfg)
	case "hook":
		err = hook(os.Args[2:])
	case "segments":
		err = segments(os.Args[2:])
	case "inspect":
		err = inspect(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "easyeye-lab:", err)
		os.Exit(1)
	}
}

// hookEvent 是钩子命令发给实验台的内容。MediaMTX 通过环境变量传入路径和录像文件信息。
type hookEvent struct {
	Event           string `json:"event"`
	Path            string `json:"path"`
	SegmentPath     string `json:"segmentPath,omitempty"`
	SegmentDuration string `json:"segmentDuration,omitempty"`
	SourceType      string `json:"sourceType,omitempty"`
	At              string `json:"at"`
}

// hook 把事件转发给实验台。地址和令牌来自 MediaMTX 继承给钩子进程的环境变量，不出现在命令行中。
func hook(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: easyeye-lab hook <event>")
	}
	ev := hookEvent{
		Event:           args[0],
		Path:            os.Getenv("MTX_PATH"),
		SegmentPath:     os.Getenv("MTX_SEGMENT_PATH"),
		SegmentDuration: os.Getenv("MTX_SEGMENT_DURATION"),
		SourceType:      os.Getenv("MTX_SOURCE_TYPE"),
		At:              time.Now().Format(time.RFC3339Nano),
	}
	body, _ := json.Marshal(ev)
	req, err := http.NewRequest(http.MethodPost, os.Getenv("EASYEYE_HOOK_URL"), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("X-Hook-Token", os.Getenv("EASYEYE_HOOK_TOKEN"))
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("hook rejected: HTTP %d", resp.StatusCode)
	}
	return nil
}
