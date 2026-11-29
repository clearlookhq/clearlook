package notify

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Sealer encrypts secrets kept in the database (channel webhooks, bot tokens, OAuth tokens, SSO and
// AI keys, authenticator secrets) with AES-256-GCM, so a copy of the database alone holds nothing
// usable (security PRD 5.1, B8).
//
// Where the key lives, first found wins:
//
//	PLATFORM_MASTER_KEY        the 32 bytes in base64, from a secrets manager or systemd credential
//	PLATFORM_MASTER_KEY_FILE   a file outside the data directory (e.g. /etc/platform/master.key, 0600)
//	<data-dir>/instance.key    made on first start: the self-hosted default
//
// With the key outside the data directory, backups don't carry it: keep a copy in your password
// manager, because a restore needs it to open sealed secrets.
type Sealer struct {
	aead    cipher.AEAD
	key     []byte
	Outside bool // the key is not in the data directory
}

func OpenSealer(dataDir string) (*Sealer, error) {
	var key []byte
	outside := false
	if v := strings.TrimSpace(os.Getenv("PLATFORM_MASTER_KEY")); v != "" {
		k, err := base64.StdEncoding.DecodeString(v)
		if err != nil {
			return nil, errors.New("PLATFORM_MASTER_KEY must be 32 bytes in base64 (openssl rand -base64 32)")
		}
		key, outside = k, true
	} else if f := strings.TrimSpace(os.Getenv("PLATFORM_MASTER_KEY_FILE")); f != "" {
		k, err := os.ReadFile(f)
		if err != nil {
			return nil, errors.New("PLATFORM_MASTER_KEY_FILE can't be read: " + err.Error())
		}
		key, outside = k, true
	} else {
		path := filepath.Join(dataDir, "instance.key")
		k, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			k = make([]byte, 32)
			if _, err := rand.Read(k); err != nil {
				return nil, err
			}
			if err := os.WriteFile(path, k, 0o600); err != nil {
				return nil, err
			}
		} else if err != nil {
			return nil, err
		}
		key = k
	}
	if len(key) != 32 {
		return nil, errors.New("instance.key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: aead, key: key, Outside: outside}, nil
}

func (s *Sealer) Seal(plain string) []byte {
	nonce := make([]byte, s.aead.NonceSize())
	rand.Read(nonce)
	return s.aead.Seal(nonce, nonce, []byte(plain), nil)
}

func (s *Sealer) Open(sealed []byte) (string, error) {
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return "", errors.New("sealed value too short")
	}
	p, err := s.aead.Open(nil, sealed[:n], sealed[n:], nil)
	return string(p), err
}

// MAC signs data with a key derived from the instance key (for cookies that must not be forged).
func (s *Sealer) MAC(purpose string, data []byte) []byte {
	k := hmac.New(sha256.New, s.key)
	k.Write([]byte("mac:" + purpose))
	m := hmac.New(sha256.New, k.Sum(nil))
	m.Write(data)
	return m.Sum(nil)
}
