package engine

import (
	"encoding/hex"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

const tcpListen = "0A"

// checkListeners 检查 /proc/net/tcp 格式的表：ports 中的端口如果在非回环地址上处于监听状态，返回错误。
func checkListeners(tables []string, ports []int) error {
	for _, table := range tables {
		for _, line := range strings.Split(table, "\n")[1:] {
			f := strings.Fields(line)
			if len(f) < 4 || f[3] != tcpListen {
				continue
			}
			addr, port, ok := parseProcAddr(f[1])
			if !ok || !slices.Contains(ports, port) {
				continue
			}
			if !addr.IsLoopback() {
				return fmt.Errorf("internal port %d is listening on %s; it must only listen on 127.0.0.1 "+
					"(another program may be using it: change EASYEYE_MTX_PORT_BASE)", port, addr)
			}
		}
	}
	return nil
}

// parseProcAddr 解析 /proc/net/tcp 中的地址，例如 0100007F:4842（127.0.0.1:18498）。
// 地址按 32 位字（小端）存储；IPv6 是 4 个这样的字。
func parseProcAddr(s string) (netip.Addr, int, bool) {
	host, portHex, ok := strings.Cut(s, ":")
	if !ok {
		return netip.Addr{}, 0, false
	}
	port, err := strconv.ParseUint(portHex, 16, 16)
	if err != nil {
		return netip.Addr{}, 0, false
	}
	raw, err := hex.DecodeString(host)
	if err != nil || (len(raw) != 4 && len(raw) != 16) {
		return netip.Addr{}, 0, false
	}
	for i := 0; i < len(raw); i += 4 {
		raw[i], raw[i+1], raw[i+2], raw[i+3] = raw[i+3], raw[i+2], raw[i+1], raw[i]
	}
	addr, _ := netip.AddrFromSlice(raw)
	return addr.Unmap(), int(port), true
}

// parseDefaultRoute 从 /proc/net/route 中找出目标为 0.0.0.0、掩码为 0 的路由所在网卡，有多条时取跃点数最小的。
func parseDefaultRoute(table string) string {
	best, bestMetric := "", -1
	for _, line := range strings.Split(table, "\n")[1:] {
		f := strings.Fields(line)
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		metric, err := strconv.Atoi(f[6])
		if err != nil {
			continue
		}
		if bestMetric < 0 || metric < bestMetric {
			best, bestMetric = f[0], metric
		}
	}
	return best
}
