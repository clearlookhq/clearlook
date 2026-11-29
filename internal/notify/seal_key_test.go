package notify

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

// The key may live outside the data directory; then nothing is written there, and only the same
// key opens what was sealed.
func TestSealerKeyOutside(t *testing.T) {
	dir := t.TempDir()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	t.Setenv("PLATFORM_MASTER_KEY", base64.StdEncoding.EncodeToString(key))
	s, err := OpenSealer(dir)
	if err != nil || !s.Outside {
		t.Fatalf("env key: %v %v", err, s)
	}
	if _, err := os.Stat(filepath.Join(dir, "instance.key")); !os.IsNotExist(err) {
		t.Fatal("a key was written into the data directory")
	}
	sealed := s.Seal("xoxb-secret")
	t.Setenv("PLATFORM_MASTER_KEY", "")
	f := filepath.Join(t.TempDir(), "master.key")
	os.WriteFile(f, key, 0o600)
	t.Setenv("PLATFORM_MASTER_KEY_FILE", f)
	s2, err := OpenSealer(dir)
	if err != nil || !s2.Outside {
		t.Fatalf("file key: %v", err)
	}
	if v, err := s2.Open(sealed); err != nil || v != "xoxb-secret" {
		t.Fatalf("open with the same key from a file: %q %v", v, err)
	}
	t.Setenv("PLATFORM_MASTER_KEY_FILE", "")
	s3, _ := OpenSealer(dir) // a fresh data-dir key
	if _, err := s3.Open(sealed); err == nil {
		t.Fatal("a different key opened the secret")
	}
}
