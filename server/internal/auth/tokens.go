package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// newToken 生成 256 位随机令牌（base64url，无填充）及其 SHA-256 哈希。数据库只存哈希（docs/04 §4.3）。
func newToken() (token string, hash []byte) {
	b := make([]byte, 32)
	rand.Read(b)
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashToken(token)
}

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// csrfToken 由会话令牌派生 CSRF 令牌。不知道 HttpOnly 的会话令牌就算不出它，
// 所以即使攻击者能写入 Cookie（例如同一域名下的其他服务），也伪造不了双重提交的值。
func csrfToken(sessionToken string) string {
	h := sha256.Sum256([]byte("easyeye-csrf-v1|" + sessionToken))
	return base64.RawURLEncoding.EncodeToString(h[:])
}
