package onvif

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Discovered 是 WS-Discovery 找到的一台设备。
type Discovered struct {
	Address string // 设备的 IP
	Port    int    // ONVIF 服务端口
	XAddr   string // 设备服务地址
	Name    string // 从 Scopes 中取的名称（onvif://www.onvif.org/name/…），可能为空
	Model   string // onvif://www.onvif.org/hardware/…
}

const discoveryAddr = "239.255.255.250:3702"

// Discover 向局域网组播 WS-Discovery Probe（类型 NetworkVideoTransmitter），收集 wait 时间内的响应（docs/03 §3.3）。
// 需要 host 网络；bridge 网络下收不到响应，返回空列表。
func Discover(ctx context.Context, wait time.Duration) ([]Discovered, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	dst, err := net.ResolveUDPAddr("udp4", discoveryAddr)
	if err != nil {
		return nil, err
	}
	probe := probeMessage(newMessageID())
	// UDP 可能丢包，发两次
	for range 2 {
		if _, err := conn.WriteToUDP(probe, dst); err != nil {
			return nil, err
		}
	}
	deadline := time.Now().Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetReadDeadline(deadline)
	seen := map[string]int{}
	var out []Discovered
	buf := make([]byte, 64<<10)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			break // 超时
		}
		for _, d := range ParseProbeMatches(buf[:n], from.IP.String()) {
			if i, ok := seen[d.Address]; ok {
				if out[i].Name == "" {
					out[i].Name = d.Name
				}
				continue
			}
			seen[d.Address] = len(out)
			out = append(out, d)
		}
		if ctx.Err() != nil {
			break
		}
	}
	return out, nil
}

func newMessageID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return "uuid:" + h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func probeMessage(id string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>` +
		`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:a="http://schemas.xmlsoap.org/ws/2004/08/addressing"` +
		` xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery" xmlns:dn="http://www.onvif.org/ver10/network/wsdl">` +
		`<s:Header><a:Action s:mustUnderstand="1">http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe</a:Action>` +
		`<a:MessageID>` + id + `</a:MessageID><a:ReplyTo><a:Address>http://schemas.xmlsoap.org/ws/2004/08/addressing/role/anonymous</a:Address></a:ReplyTo>` +
		`<a:To s:mustUnderstand="1">urn:schemas-xmlsoap-org:ws:2005:04:discovery</a:To></s:Header>` +
		`<s:Body><d:Probe><d:Types>dn:NetworkVideoTransmitter</d:Types></d:Probe></s:Body></s:Envelope>`)
}

// ParseProbeMatches 解析 ProbeMatches 响应。from 是响应的来源 IP：设备地址以它为准，
// XAddrs 中的地址只用来取端口（有的设备填的是另一块网卡的地址）。
func ParseProbeMatches(data []byte, from string) []Discovered {
	var env struct {
		Matches []struct {
			Types  string `xml:"Types"`
			Scopes string `xml:"Scopes"`
			XAddrs string `xml:"XAddrs"`
		} `xml:"Body>ProbeMatches>ProbeMatch"`
	}
	if xml.Unmarshal(data, &env) != nil {
		return nil
	}
	var out []Discovered
	for _, m := range env.Matches {
		d := Discovered{Address: from, Port: 80}
		for _, x := range strings.Fields(m.XAddrs) {
			u, err := url.Parse(x)
			if err != nil || u.Scheme != "http" || u.Host == "" {
				continue
			}
			// 优先选主机就是来源 IP 的地址
			if d.XAddr == "" || u.Hostname() == from {
				d.XAddr = x
				d.Port = 80
				if port, err := strconv.Atoi(u.Port()); err == nil && port > 0 && port < 65536 {
					d.Port = port
				}
			}
		}
		if d.XAddr == "" {
			continue
		}
		for _, s := range strings.Fields(m.Scopes) {
			if v, ok := scope(s, "name"); ok {
				d.Name = v
			}
			if v, ok := scope(s, "hardware"); ok {
				d.Model = v
			}
		}
		out = append(out, d)
	}
	return out
}

// scope 取 onvif://www.onvif.org/<key>/<value> 中的 value（URL 解码，最长 64 字节）。
func scope(s, key string) (string, bool) {
	prefix := "onvif://www.onvif.org/" + key + "/"
	if !strings.HasPrefix(strings.ToLower(s), prefix) {
		return "", false
	}
	v, err := url.PathUnescape(s[len(prefix):])
	if err != nil {
		v = s[len(prefix):]
	}
	v = strings.TrimSpace(strings.ReplaceAll(v, "_", " "))
	if len(v) > 64 {
		v = v[:64]
	}
	return v, v != ""
}
