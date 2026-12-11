// Package mdns 在局域网广播 EasyEye 服务（docs/03 §9.4），供 App 用 NsdManager 发现服务器。
// 只实现响应和通告（RFC 6762、6763 中需要的部分），不做查询，也不做名称冲突检测：实例名带服务器 ID，不会重复。
package mdns

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"
)

// ServiceType 是 App 搜索的服务类型。
const ServiceType = "_easyeye._tcp"

const (
	port       = 5353
	ttlHost    = 120  // SRV、A
	ttlService = 4500 // PTR、TXT（RFC 6762 §10）
	cacheFlush = 1 << 15
)

var group = net.IPv4(224, 0, 0, 251)

// Server 描述要广播的服务。Name 和 TXT 在每次响应时调用，服务器名称修改后不需要重启。
type Server struct {
	ID    string // 服务器 ID，用于实例名和主机名
	Port  int    // HTTP 端口
	Name  func() string
	TXT   func() []string
	Iface *net.Interface // 广播用的网卡，为空时由系统选择
	Log   *slog.Logger
}

// Run 加入组播组并回答查询，直到 ctx 结束；结束时发送 TTL 为 0 的告别报文。
func (s *Server) Run(ctx context.Context) error {
	conn, err := net.ListenMulticastUDP("udp4", s.Iface, &net.UDPAddr{IP: group, Port: port})
	if err != nil {
		return err
	}
	defer conn.Close()
	pc := ipv4.NewPacketConn(conn)
	if s.Iface != nil {
		_ = pc.SetMulticastInterface(s.Iface)
	}
	_ = pc.SetMulticastTTL(255)
	dst := &net.UDPAddr{IP: group, Port: port}

	// 启动时通告两次，间隔 1 秒（RFC 6762 §8.3）
	go func() {
		for i := range 2 {
			if msg, err := s.announce(ttlHost, ttlService); err == nil {
				_, _ = conn.WriteToUDP(msg, dst)
			}
			if i == 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
			}
		}
	}()
	go func() {
		<-ctx.Done()
		if msg, err := s.announce(0, 0); err == nil {
			_, _ = conn.WriteToUDP(msg, dst)
		}
		conn.Close()
	}()
	s.Log.Info("mdns advertising", "service", ServiceType, "instance", s.instance(), "port", s.Port)

	buf := make([]byte, 9000)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		resp, unicast := s.answer(buf[:n], from.Port)
		if resp == nil {
			continue
		}
		to := dst
		if unicast {
			to = from
		}
		_, _ = conn.WriteToUDP(resp, to)
	}
}

func (s *Server) shortID() string {
	id := strings.ReplaceAll(s.ID, "-", "")
	if len(id) > 8 {
		id = id[:8]
	}
	return strings.ToLower(id)
}

// instance 是实例名：服务器名称加服务器 ID 的前 8 位，例如“我的家 (6f1c2a5e)”。同一网络里有两台 EasyEye 时也不会重名。
func (s *Server) instance() string {
	name := strings.NewReplacer(".", " ", "\\", " ").Replace(strings.TrimSpace(s.Name()))
	suffix := " (" + s.shortID() + ")"
	// DNS 标签最长 63 字节，按 UTF-8 字符截断
	for len(name)+len(suffix) > 63 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	if name == "" {
		name = "EasyEye"
	}
	return name + suffix
}

func (s *Server) names() (service, instance, host dnsmessage.Name, err error) {
	if service, err = dnsmessage.NewName(ServiceType + ".local."); err != nil {
		return
	}
	if instance, err = dnsmessage.NewName(s.instance() + "." + ServiceType + ".local."); err != nil {
		return
	}
	host, err = dnsmessage.NewName("easyeye-" + s.shortID() + ".local.")
	return
}

// addrs 返回广播网卡上的 IPv4 地址。
func (s *Server) addrs() []net.IP {
	var list []net.Addr
	if s.Iface != nil {
		list, _ = s.Iface.Addrs()
	} else {
		list, _ = net.InterfaceAddrs()
	}
	var out []net.IP
	for _, a := range list {
		if n, ok := a.(*net.IPNet); ok {
			if ip := n.IP.To4(); ip != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
				out = append(out, ip)
			}
		}
	}
	return out
}

// announce 生成主动通告：PTR、SRV、TXT、A 都放在回答部分。TTL 为 0 时是告别报文。
func (s *Server) announce(hostTTL, serviceTTL uint32) ([]byte, error) {
	service, instance, host, err := s.names()
	if err != nil {
		return nil, err
	}
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{Response: true, Authoritative: true})
	b.EnableCompression()
	if err := b.StartAnswers(); err != nil {
		return nil, err
	}
	if err := s.records(&b, service, instance, host, hostTTL, serviceTTL, true, true, true, true); err != nil {
		return nil, err
	}
	return b.Finish()
}

// records 写入选中的记录。
func (s *Server) records(b *dnsmessage.Builder, service, instance, host dnsmessage.Name, hostTTL, serviceTTL uint32, ptr, srv, txt, a bool) error {
	hdr := func(name dnsmessage.Name, ttl uint32, flush bool) dnsmessage.ResourceHeader {
		class := dnsmessage.ClassINET
		if flush {
			class |= cacheFlush
		}
		return dnsmessage.ResourceHeader{Name: name, Class: class, TTL: ttl}
	}
	if ptr {
		if err := b.PTRResource(hdr(service, serviceTTL, false), dnsmessage.PTRResource{PTR: instance}); err != nil {
			return err
		}
	}
	if srv {
		if err := b.SRVResource(hdr(instance, hostTTL, true), dnsmessage.SRVResource{Port: uint16(s.Port), Target: host}); err != nil {
			return err
		}
	}
	if txt {
		t := s.TXT()
		if len(t) == 0 {
			t = []string{""}
		}
		if err := b.TXTResource(hdr(instance, serviceTTL, true), dnsmessage.TXTResource{TXT: t}); err != nil {
			return err
		}
	}
	if a {
		for _, ip := range s.addrs() {
			if err := b.AResource(hdr(host, hostTTL, true), dnsmessage.AResource{A: [4]byte(ip)}); err != nil {
				return err
			}
		}
	}
	return nil
}

// answer 回答一个查询。fromPort 不是 5353 时是普通 DNS 客户端（RFC 6762 §6.7），单播回复并带上问题和查询 ID；
// 问题设置了 QU 位时也单播回复。不认识的查询返回 nil。
func (s *Server) answer(query []byte, fromPort int) (resp []byte, unicast bool) {
	var p dnsmessage.Parser
	h, err := p.Start(query)
	if err != nil || h.Response {
		return nil, false
	}
	qs, err := p.AllQuestions()
	if err != nil {
		return nil, false
	}
	service, instance, host, err := s.names()
	if err != nil {
		return nil, false
	}
	meta, _ := dnsmessage.NewName("_services._dns-sd._udp.local.")
	eq := func(a, b dnsmessage.Name) bool { return strings.EqualFold(a.String(), b.String()) }
	legacy := fromPort != port

	var ptr, srv, txt, a, enumerate bool
	var asked []dnsmessage.Question
	for _, q := range qs {
		if q.Class&cacheFlush != 0 { // QU 位
			unicast = true
		}
		anyType := q.Type == dnsmessage.TypeALL
		switch {
		case eq(q.Name, service) && (q.Type == dnsmessage.TypePTR || anyType):
			ptr = true
		case eq(q.Name, meta) && (q.Type == dnsmessage.TypePTR || anyType):
			enumerate = true
		case eq(q.Name, instance) && (q.Type == dnsmessage.TypeSRV || anyType):
			srv = true
		case eq(q.Name, instance) && q.Type == dnsmessage.TypeTXT:
			txt = true
		case eq(q.Name, host) && (q.Type == dnsmessage.TypeA || anyType):
			a = true
		default:
			continue
		}
		if anyType && eq(q.Name, instance) {
			txt = true
		}
		asked = append(asked, dnsmessage.Question{Name: q.Name, Type: q.Type, Class: dnsmessage.ClassINET})
	}
	if !ptr && !srv && !txt && !a && !enumerate {
		return nil, false
	}

	hdr := dnsmessage.Header{Response: true, Authoritative: true}
	if legacy {
		hdr.ID = h.ID
		unicast = true
	}
	b := dnsmessage.NewBuilder(nil, hdr)
	b.EnableCompression()
	if legacy {
		if err := b.StartQuestions(); err != nil {
			return nil, false
		}
		for _, q := range asked {
			if err := b.Question(q); err != nil {
				return nil, false
			}
		}
	}
	if err := b.StartAnswers(); err != nil {
		return nil, false
	}
	if enumerate {
		if err := b.PTRResource(dnsmessage.ResourceHeader{Name: meta, Class: dnsmessage.ClassINET, TTL: ttlService},
			dnsmessage.PTRResource{PTR: service}); err != nil {
			return nil, false
		}
	}
	if err := s.records(&b, service, instance, host, ttlHost, ttlService, ptr, srv, txt, a); err != nil {
		return nil, false
	}
	// 问 PTR 时，把 SRV、TXT、A 放进附加部分，客户端不用再查一次（RFC 6763 §12）
	if ptr || srv {
		if err := b.StartAdditionals(); err != nil {
			return nil, false
		}
		if err := s.records(&b, service, instance, host, ttlHost, ttlService, false, ptr && !srv, ptr && !txt, !a); err != nil {
			return nil, false
		}
	}
	out, err := b.Finish()
	if err != nil {
		return nil, false
	}
	return out, unicast
}
