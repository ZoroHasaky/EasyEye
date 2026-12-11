package mdns

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func testServer() *Server {
	return &Server{
		ID: "6f1c2a5e-8f0b-4c3d-9e2a-1b7d5c4a3f20", Port: 8800,
		Name: func() string { return "我的家" },
		TXT:  func() []string { return []string{"id=6f1c2a5e-8f0b-4c3d-9e2a-1b7d5c4a3f20", "name=我的家", "api=1"} },
		Log:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func query(t *testing.T, id uint16, name string, typ dnsmessage.Type, qu bool) []byte {
	t.Helper()
	class := dnsmessage.ClassINET
	if qu {
		class |= cacheFlush
	}
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: id})
	_ = b.StartQuestions()
	_ = b.Question(dnsmessage.Question{Name: dnsmessage.MustNewName(name), Type: typ, Class: class})
	msg, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return msg
}

func parse(t *testing.T, msg []byte) (dnsmessage.Header, []dnsmessage.Question, []dnsmessage.Resource) {
	t.Helper()
	var m dnsmessage.Message
	if err := m.Unpack(msg); err != nil {
		t.Fatal(err)
	}
	return m.Header, m.Questions, append(m.Answers, m.Additionals...)
}

func TestAnswerPTR(t *testing.T) {
	s := testServer()
	resp, unicast := s.answer(query(t, 0, "_easyeye._tcp.local.", dnsmessage.TypePTR, false), 5353)
	if resp == nil || unicast {
		t.Fatalf("resp %v unicast %v", resp != nil, unicast)
	}
	h, _, rrs := parse(t, resp)
	if !h.Response || !h.Authoritative {
		t.Fatalf("header %+v", h)
	}
	got := map[dnsmessage.Type]dnsmessage.Resource{}
	for _, r := range rrs {
		got[r.Header.Type] = r
	}
	ptr, ok := got[dnsmessage.TypePTR].Body.(*dnsmessage.PTRResource)
	if !ok || !strings.HasSuffix(ptr.PTR.String(), " (6f1c2a5e)._easyeye._tcp.local.") {
		t.Fatalf("ptr %+v", got[dnsmessage.TypePTR])
	}
	srv, ok := got[dnsmessage.TypeSRV].Body.(*dnsmessage.SRVResource)
	if !ok || srv.Port != 8800 || srv.Target.String() != "easyeye-6f1c2a5e.local." {
		t.Fatalf("srv %+v", got[dnsmessage.TypeSRV])
	}
	txt, ok := got[dnsmessage.TypeTXT].Body.(*dnsmessage.TXTResource)
	if !ok || len(txt.TXT) != 3 || txt.TXT[2] != "api=1" {
		t.Fatalf("txt %+v", got[dnsmessage.TypeTXT])
	}
}

func TestAnswerLegacyAndQU(t *testing.T) {
	s := testServer()
	// 普通 DNS 客户端（源端口不是 5353）：单播回复，带上查询 ID 和问题
	resp, unicast := s.answer(query(t, 4242, "_easyeye._tcp.local.", dnsmessage.TypePTR, false), 50123)
	h, qs, _ := parse(t, resp)
	if !unicast || h.ID != 4242 || len(qs) != 1 {
		t.Fatalf("legacy: unicast %v id %d questions %d", unicast, h.ID, len(qs))
	}
	// QU 位：单播回复
	if _, unicast := s.answer(query(t, 0, "_easyeye._tcp.local.", dnsmessage.TypePTR, true), 5353); !unicast {
		t.Fatal("QU question should get a unicast reply")
	}
	// 服务枚举
	resp, _ = s.answer(query(t, 0, "_services._dns-sd._udp.local.", dnsmessage.TypePTR, false), 5353)
	if _, _, rrs := parse(t, resp); len(rrs) == 0 || rrs[0].Body.(*dnsmessage.PTRResource).PTR.String() != "_easyeye._tcp.local." {
		t.Fatalf("enumeration %+v", rrs)
	}
	// 别的服务、别人的应答：不回答
	if resp, _ := s.answer(query(t, 0, "_airplay._tcp.local.", dnsmessage.TypePTR, false), 5353); resp != nil {
		t.Fatal("answered another service")
	}
	if resp, _ := s.announce(120, 4500); resp != nil {
		if r, _ := s.answer(resp, 5353); r != nil {
			t.Fatal("answered a response")
		}
	}
	if r, _ := s.answer([]byte("garbage"), 5353); r != nil {
		t.Fatal("answered garbage")
	}
}

func TestInstanceName(t *testing.T) {
	s := testServer()
	if got := s.instance(); got != "我的家 (6f1c2a5e)" {
		t.Fatalf("%q", got)
	}
	s.Name = func() string { return strings.Repeat("长", 40) + ".x" }
	if got := s.instance(); len(got) > 63 || !strings.HasSuffix(got, " (6f1c2a5e)") || strings.Contains(got, ".") {
		t.Fatalf("%q (%d bytes)", got, len(got))
	}
	// 告别报文 TTL 为 0
	msg, err := s.announce(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, rrs := parse(t, msg); len(rrs) < 3 || rrs[0].Header.TTL != 0 {
		t.Fatalf("goodbye %+v", rrs)
	}
}

func FuzzAnswer(f *testing.F) {
	f.Add([]byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0})
	s := testServer()
	f.Fuzz(func(t *testing.T, data []byte) { _, _ = s.answer(data, 5353) })
}
