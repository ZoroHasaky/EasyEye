package secrets

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestKeysArePersistent(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	k1, err := s.MasterKey()
	if err != nil || len(k1) != masterKeySize {
		t.Fatalf("master key %d bytes, err %v", len(k1), err)
	}
	id1, err := s.IdentityKey()
	if err != nil {
		t.Fatal(err)
	}

	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	k2, err := s2.MasterKey()
	if err != nil || !bytes.Equal(k1, k2) {
		t.Fatalf("master key changed (err %v)", err)
	}
	id2, err := s2.IdentityKey()
	if err != nil || !id1.Equal(id2) {
		t.Fatalf("identity key changed (err %v)", err)
	}

	if runtime.GOOS != "windows" {
		for _, name := range []string{"", masterKeyFile, serverKeyFile} {
			st, err := os.Stat(filepath.Join(dir, "secrets", name))
			if err != nil {
				t.Fatal(err)
			}
			want := os.FileMode(0o600)
			if name == "" {
				want = 0o700
			}
			if st.Mode().Perm() != want {
				t.Errorf("%q: mode %v, want %v", name, st.Mode().Perm(), want)
			}
		}
	}
}

func TestRejectsCorruptKeys(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(masterKeyFile), []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MasterKey(); err == nil {
		t.Error("short master key should be rejected")
	}
	if err := os.WriteFile(s.Path(serverKeyFile), []byte("not pem"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.IdentityKey(); err == nil {
		t.Error("garbage identity key should be rejected")
	}
}

func TestSetupCode(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetupCode(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("no code yet: err %v", err)
	}
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		code, err := s.NewSetupCode()
		if err != nil {
			t.Fatal(err)
		}
		if len(code) != setupCodeLen || strings.Trim(code, setupCodeAlphabet) != "" {
			t.Fatalf("bad code %q", code)
		}
		seen[code] = true
		got, err := s.SetupCode()
		if err != nil || got != code {
			t.Fatalf("read back %q (err %v), want %q", got, err, code)
		}
	}
	if len(seen) < 19 {
		t.Fatalf("codes are not random: %v", seen)
	}
	if err := s.RemoveSetupCode(); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveSetupCode(); err != nil {
		t.Fatalf("removing twice: %v", err)
	}
	if _, err := s.SetupCode(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("after remove: err %v", err)
	}
}
