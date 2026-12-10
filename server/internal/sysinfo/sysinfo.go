// Package sysinfo 读取宿主机信息：磁盘空间、网卡地址。
package sysinfo

import (
	"net"
	"net/netip"
	"sync"
	"time"
)

// LocalPrefixes 返回本机各网卡的地址段，缓存 1 分钟（DHCP 可能改变地址）。
// 用于判断请求是否来自外网：同一网段的公网 IPv6 地址仍算局域网（docs/04 §6.2）。
type LocalPrefixes struct {
	mu       sync.Mutex
	prefixes []netip.Prefix
	at       time.Time
}

func (l *LocalPrefixes) Get() []netip.Prefix {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.prefixes != nil && time.Since(l.at) < time.Minute {
		return l.prefixes
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return l.prefixes
	}
	var out []netip.Prefix
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		if !ok {
			continue
		}
		bits, _ := n.Mask.Size()
		ip = ip.Unmap()
		if ip.Is4() && bits > 32 {
			bits -= 96
		}
		if p, err := ip.Prefix(bits); err == nil {
			out = append(out, p)
		}
	}
	l.prefixes, l.at = out, time.Now()
	return out
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// IsPublic 判断地址是否为公网地址。私有地址、回环、链路本地、运营商级 NAT（100.64.0.0/10，Tailscale 也用这一段）都不算。
func IsPublic(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsValid() && a.IsGlobalUnicast() && !a.IsPrivate() && !cgnat.Contains(a)
}
