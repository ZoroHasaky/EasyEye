package onvif

import (
	"crypto/md5" //nolint:gosec // HTTP Digest（RFC 2617）规定用 MD5
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"strings"
)

// digestAuth 按 WWW-Authenticate 质询生成 HTTP Digest 认证头（RFC 7616，支持 MD5 和 SHA-256，qop=auth）。
// 有的摄像头不接受 WS-UsernameToken，只接受 HTTP Digest（docs/03 §3.3）。
func digestAuth(challenge, method, uri, username, password string) (string, error) {
	cb := make([]byte, 8)
	_, _ = rand.Read(cb)
	return digestWith(hex.EncodeToString(cb), challenge, method, uri, username, password)
}

func digestWith(cnonce, challenge, method, uri, username, password string) (string, error) {
	p := parseChallenge(challenge)
	realm, nonce := p["realm"], p["nonce"]
	if nonce == "" {
		return "", errors.New("onvif: digest challenge without nonce")
	}
	var newHash func() hash.Hash
	switch strings.ToUpper(p["algorithm"]) {
	case "", "MD5":
		newHash = md5.New
	case "SHA-256":
		newHash = sha256.New
	default:
		return "", fmt.Errorf("onvif: unsupported digest algorithm %q", p["algorithm"])
	}
	h := func(s string) string {
		x := newHash()
		x.Write([]byte(s))
		return hex.EncodeToString(x.Sum(nil))
	}
	ha1 := h(username + ":" + realm + ":" + password)
	ha2 := h(method + ":" + uri)
	qop := ""
	for _, q := range strings.Split(p["qop"], ",") {
		if strings.TrimSpace(q) == "auth" {
			qop = "auth"
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, `Digest username="%s", realm="%s", nonce="%s", uri="%s"`, quote(username), quote(realm), quote(nonce), quote(uri))
	if qop != "" {
		nc := "00000001"
		fmt.Fprintf(&b, `, qop=auth, nc=%s, cnonce="%s", response="%s"`, nc, cnonce, h(ha1+":"+nonce+":"+nc+":"+cnonce+":auth:"+ha2))
	} else {
		fmt.Fprintf(&b, `, response="%s"`, h(ha1+":"+nonce+":"+ha2))
	}
	if a := p["algorithm"]; a != "" {
		fmt.Fprintf(&b, ", algorithm=%s", a)
	}
	if o := p["opaque"]; o != "" {
		fmt.Fprintf(&b, `, opaque="%s"`, quote(o))
	}
	return b.String(), nil
}

func quote(s string) string { return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) }

// parseChallenge 解析 `Digest realm="x", nonce="y", qop="auth,auth-int"` 中的参数。
func parseChallenge(v string) map[string]string {
	out := map[string]string{}
	v = strings.TrimSpace(v)
	if i := strings.IndexByte(v, ' '); i >= 0 {
		v = v[i+1:]
	}
	for len(v) > 0 {
		v = strings.TrimLeft(v, " ,")
		eq := strings.IndexByte(v, '=')
		if eq <= 0 {
			break
		}
		key := strings.ToLower(strings.TrimSpace(v[:eq]))
		v = v[eq+1:]
		var val string
		if strings.HasPrefix(v, `"`) {
			var b strings.Builder
			i := 1
			for ; i < len(v) && v[i] != '"'; i++ {
				if v[i] == '\\' && i+1 < len(v) {
					i++
				}
				b.WriteByte(v[i])
			}
			val, v = b.String(), v[min(i+1, len(v)):]
		} else {
			end := strings.IndexByte(v, ',')
			if end < 0 {
				end = len(v)
			}
			val, v = strings.TrimSpace(v[:end]), v[end:]
		}
		out[key] = val
	}
	return out
}
