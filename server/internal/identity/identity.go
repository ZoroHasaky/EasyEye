// Package identity 是服务器身份：服务器 ID 和 ECDSA P-256 身份密钥（docs/03 §9.4）。
//
// App 首次添加服务器时保存公钥（扫码时核对指纹），之后每次连接都先请求带 nonce 的 /system/info 并验证签名，
// 确认是同一台服务器后才发送令牌，防止手机在别的网络里把令牌发给占用相同局域网地址的其他设备。
package identity

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"easyeye/internal/db"
)

const settingServerID = "server.id"

type Identity struct {
	ID string
	// PublicKey 是 SPKI DER 编码的公钥
	PublicKey []byte
	// Fingerprint 是 SHA-256(PublicKey) 的小写十六进制
	Fingerprint string
	key         *ecdsa.PrivateKey
}

// Settings 是保存服务器 ID 所需的设置读写接口，由 *db.DB 实现。
type Settings interface {
	GetSetting(ctx context.Context, key string, v any) error
	PutSetting(ctx context.Context, key string, v any) error
}

// Load 读取服务器 ID（不存在时生成），与身份私钥组成 Identity。
func Load(ctx context.Context, settings Settings, key *ecdsa.PrivateKey) (*Identity, error) {
	var id string
	err := settings.GetSetting(ctx, settingServerID, &id)
	if errors.Is(err, db.ErrNotFound) {
		id = uuid.NewString()
		err = settings.PutSetting(ctx, settingServerID, id)
	}
	if err != nil {
		return nil, fmt.Errorf("server id: %w", err)
	}
	return New(id, key)
}

func New(id string, key *ecdsa.PrivateKey) (*Identity, error) {
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(der)
	return &Identity{ID: id, PublicKey: der, Fingerprint: hex.EncodeToString(sum[:]), key: key}, nil
}

// PublicKeyBase64 用于接口返回。
func (i *Identity) PublicKeyBase64() string { return base64.StdEncoding.EncodeToString(i.PublicKey) }

// DisplayFingerprint 是界面上显示的形式：前 16 位，每 4 位一组，例如 3f9a-0c1d-5e7b-2a44。
func (i *Identity) DisplayFingerprint() string {
	f := i.Fingerprint[:16]
	return strings.Join([]string{f[0:4], f[4:8], f[8:12], f[12:16]}, "-")
}

// ErrBadNonce 表示 nonce 不是 16～64 字节的 Base64URL 编码。
var ErrBadNonce = errors.New("nonce must be 16-64 random bytes, base64url without padding")

// SignNonce 对 "easyeye-info-v1|<nonce>|<服务器 ID>" 签名，返回 ASN.1 DER 编码的 ECDSA 签名。
func (i *Identity) SignNonce(nonce string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(nonce)
	if err != nil || len(raw) < 16 || len(raw) > 64 {
		return nil, ErrBadNonce
	}
	digest := sha256.Sum256(SignedMessage(nonce, i.ID))
	return ecdsa.SignASN1(rand.Reader, i.key, digest[:])
}

// SignedMessage 是签名的内容，客户端按同样的方式构造后验证。
func SignedMessage(nonce, serverID string) []byte {
	return []byte("easyeye-info-v1|" + nonce + "|" + serverID)
}
