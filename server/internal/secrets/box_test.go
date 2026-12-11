package secrets

import (
	"bytes"
	"errors"
	"testing"
)

func TestBox(t *testing.T) {
	key := bytes.Repeat([]byte{7}, masterKeySize)
	b, err := NewBox(key)
	if err != nil {
		t.Fatal(err)
	}
	aad := []byte("easyeye-camera-v1|1|password")
	sealed := b.Seal([]byte("s3cret p@ss"), aad)
	if bytes.Contains(sealed, []byte("s3cret")) {
		t.Fatal("plaintext visible in ciphertext")
	}
	if again := b.Seal([]byte("s3cret p@ss"), aad); bytes.Equal(again, sealed) {
		t.Fatal("nonce must be random")
	}
	plain, err := b.Open(sealed, aad)
	if err != nil || string(plain) != "s3cret p@ss" {
		t.Fatalf("open: %q %v", plain, err)
	}

	// 密文挪到另一条记录、被篡改、换了主密钥，都打不开
	if _, err := b.Open(sealed, []byte("easyeye-camera-v1|2|password")); !errors.Is(err, ErrDecrypt) {
		t.Errorf("other record: %v", err)
	}
	tampered := bytes.Clone(sealed)
	tampered[len(tampered)-1] ^= 1
	if _, err := b.Open(tampered, aad); !errors.Is(err, ErrDecrypt) {
		t.Errorf("tampered: %v", err)
	}
	other, _ := NewBox(bytes.Repeat([]byte{8}, masterKeySize))
	if _, err := other.Open(sealed, aad); !errors.Is(err, ErrDecrypt) {
		t.Errorf("other key: %v", err)
	}
	for _, bad := range [][]byte{nil, {boxVersion}, append([]byte{9}, sealed[1:]...)} {
		if _, err := b.Open(bad, aad); !errors.Is(err, ErrDecrypt) {
			t.Errorf("malformed %v: %v", bad, err)
		}
	}
	if _, err := NewBox([]byte("short")); err == nil {
		t.Error("short key should be rejected")
	}
}
