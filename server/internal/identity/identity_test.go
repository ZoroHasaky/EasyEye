package identity

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"testing"

	"easyeye/internal/db"
)

type memSettings map[string]any

func (m memSettings) GetSetting(_ context.Context, key string, v any) error {
	s, ok := m[key].(string)
	if !ok {
		return db.ErrNotFound
	}
	*(v.(*string)) = s
	return nil
}

func (m memSettings) PutSetting(_ context.Context, key string, v any) error {
	m[key] = v
	return nil
}

func TestLoadKeepsServerID(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	settings := memSettings{}
	a, err := Load(context.Background(), settings, key)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f-]{36}$`).MatchString(a.ID) {
		t.Fatalf("id %q is not a UUID", a.ID)
	}
	b, err := Load(context.Background(), settings, key)
	if err != nil || b.ID != a.ID {
		t.Fatalf("id changed: %q -> %q (err %v)", a.ID, b.ID, err)
	}
}

func TestFingerprintAndSignature(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id, err := New("6f1c2a5e-8f0b-4c3d-9e2a-1b7d5c4a3f20", key)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := x509.ParsePKIXPublicKey(id.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(id.PublicKey)
	if id.Fingerprint != hex.EncodeToString(sum[:]) {
		t.Fatal("fingerprint is not SHA-256 of the SPKI DER")
	}
	if !regexp.MustCompile(`^[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}$`).MatchString(id.DisplayFingerprint()) {
		t.Fatalf("display fingerprint %q", id.DisplayFingerprint())
	}

	nonceBytes := make([]byte, 24)
	rand.Read(nonceBytes)
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes)
	sig, err := id.SignNonce(nonce)
	if err != nil {
		t.Fatal(err)
	}
	// 按客户端的方式验证
	digest := sha256.Sum256([]byte("easyeye-info-v1|" + nonce + "|" + id.ID))
	if !ecdsa.VerifyASN1(pub.(*ecdsa.PublicKey), digest[:], sig) {
		t.Fatal("signature does not verify")
	}
	other := sha256.Sum256([]byte("easyeye-info-v1|" + nonce + "|another-server"))
	if ecdsa.VerifyASN1(pub.(*ecdsa.PublicKey), other[:], sig) {
		t.Fatal("signature must be bound to the server id")
	}

	for _, bad := range []string{"", "short", base64.RawURLEncoding.EncodeToString(make([]byte, 15)),
		base64.RawURLEncoding.EncodeToString(make([]byte, 65)), "!!!!!!!!!!!!!!!!!!!!!!!!"} {
		if _, err := id.SignNonce(bad); !errors.Is(err, ErrBadNonce) {
			t.Errorf("nonce %q: err %v", bad, err)
		}
	}
}
