//go:build !linux

package engine

// 端口自检和默认路由只在 Linux 上实现；在 Windows 上开发时跳过。
func checkLoopbackOnly([]int) error { return nil }

func DefaultRouteInterface() string { return "" }
