// Package secrets 管理数据目录下 secrets/ 中的文件：主密钥、服务器身份私钥、初始化码
// （docs/03 §1.1、§9.4，docs/04 §3、§7）。目录权限 0700，文件权限 0600，文件不存在时生成。
package secrets

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	masterKeyFile = "master.key"
	serverKeyFile = "server.key"
	setupCodeFile = "setup-code"

	masterKeySize = 32
	// 初始化码去掉了容易混淆的 0、O、1、I、L，8 位共 40 比特
	setupCodeAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
	setupCodeLen      = 8
)

type Store struct{ dir string }

// Open 打开（必要时创建）dataDir/secrets。
func Open(dataDir string) (*Store, error) {
	dir := filepath.Join(dataDir, "secrets")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create secrets dir: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil { // #nosec G302 -- 目录需要执行位才能进入，0700 只有属主能访问
		return nil, err
	}
	return &Store{dir: dir}, nil
}

func (s *Store) Path(name string) string { return filepath.Join(s.dir, name) }

// MasterKey 返回 32 字节主密钥，用于加密摄像头密码（AES-256-GCM）。
func (s *Store) MasterKey() ([]byte, error) {
	b, err := os.ReadFile(s.Path(masterKeyFile))
	if errors.Is(err, os.ErrNotExist) {
		key := make([]byte, masterKeySize)
		rand.Read(key)
		if err := s.create(masterKeyFile, key); err != nil {
			return nil, err
		}
		return key, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) != masterKeySize {
		return nil, fmt.Errorf("%s: want %d bytes, got %d", s.Path(masterKeyFile), masterKeySize, len(b))
	}
	return b, nil
}

// IdentityKey 返回服务器身份私钥（ECDSA P-256，PKCS#8 PEM）。
func (s *Store) IdentityKey() (*ecdsa.PrivateKey, error) {
	b, err := os.ReadFile(s.Path(serverKeyFile))
	if errors.Is(err, os.ErrNotExist) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		der, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return nil, err
		}
		if err := s.create(serverKeyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})); err != nil {
			return nil, err
		}
		return key, nil
	}
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(b)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, fmt.Errorf("%s: not a PEM private key", s.Path(serverKeyFile))
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.Path(serverKeyFile), err)
	}
	key, ok := k.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, fmt.Errorf("%s: want an ECDSA P-256 key", s.Path(serverKeyFile))
	}
	return key, nil
}

// NewSetupCode 生成新的初始化码，覆盖原来的文件。每次以未初始化状态启动时调用（docs/04 §3）。
func (s *Store) NewSetupCode() (string, error) {
	buf := make([]byte, setupCodeLen)
	for i := range buf {
		buf[i] = setupCodeAlphabet[randIndex(len(setupCodeAlphabet))]
	}
	code := string(buf)
	if err := s.write(setupCodeFile, []byte(code+"\n")); err != nil {
		return "", err
	}
	return code, nil
}

// SetupCode 读取当前的初始化码。已初始化或尚未生成时返回 os.ErrNotExist。
func (s *Store) SetupCode() (string, error) {
	b, err := os.ReadFile(s.Path(setupCodeFile))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// RemoveSetupCode 在初始化完成后删除初始化码文件。
func (s *Store) RemoveSetupCode() error {
	err := os.Remove(s.Path(setupCodeFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// create 只在文件不存在时写入，防止两个进程同时生成不同的密钥。
func (s *Store) create(name string, data []byte) error {
	f, err := os.OpenFile(s.Path(name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(s.Path(name))
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// write 先写临时文件再改名，覆盖时不会留下写了一半的文件。
func (s *Store) write(name string, data []byte) error {
	tmp, err := os.CreateTemp(s.dir, "."+name+".tmp*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.Path(name))
}

// randIndex 返回 [0, n) 中均匀分布的随机数。
func randIndex(n int) int {
	limit := 256 - 256%n // 拒绝采样，避免取模偏差
	var b [1]byte
	for {
		rand.Read(b[:])
		if int(b[0]) < limit {
			return int(b[0]) % n
		}
	}
}
