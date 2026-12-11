package engine

import "os"

// checkLoopbackOnly 读取 /proc/net/tcp、tcp6，确认内部端口只监听在回环地址上（docs/03 §1.1 第 5 步）。
// host 网络模式下监听地址决定了端口是否暴露在局域网中。
func checkLoopbackOnly(ports []int) error {
	var tables []string
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue // 没有 IPv6 时 tcp6 不存在
		}
		tables = append(tables, string(b))
	}
	return checkListeners(tables, ports)
}

// DefaultRouteInterface 返回默认路由所在的网卡（/proc/net/route 中目标为 0.0.0.0 的那一行），找不到时返回空字符串。
func DefaultRouteInterface() string {
	b, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	return parseDefaultRoute(string(b))
}
