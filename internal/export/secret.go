// Package export is "Store a copy in your own space" (PRD 39): every 6 hours, a team's raw data
// is copied as ZSTD Parquet files to a place the team owns (a storage bucket, an AWS bucket through
// a write-only role, or its Google Drive), with a manifest written last so a half-written run is
// never seen. It is a copy, not a move: dashboards keep answering from this install.
//
//	secret.go   envelope encryption for the one secret a destination may hold
//	dest.go     where files go: S3-compatible buckets (R2, B2, S3), AWS roles, Google Drive
//	engine.go   windows, runs, retries, pauses, the file index
//	api.go      the screens' API
//
// Decryption lives only in this package (PRD 39.13.1).
package export

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
)

// Wrapper is the instance key (notify.Sealer): it wraps each row's data key.
type Wrapper interface {
	Seal(plain string) []byte
	Open(sealed []byte) (string, error)
}

type envelope struct {
	V     int    `json:"v"`
	Key   []byte `json:"k"` // the data key, wrapped by the instance key
	Nonce []byte `json:"n"`
	Data  []byte `json:"c"`
}

// aad binds a ciphertext to its row, so sealed secrets cannot be swapped between destinations
func aad(destID int64, kind string) []byte {
	return []byte(fmt.Sprintf("export_destination:%d:%s", destID, kind))
}

func sealSecret(w Wrapper, destID int64, kind, plain string) ([]byte, error) {
	dk := make([]byte, 32)
	if _, err := rand.Read(dk); err != nil {
		return nil, err
	}
	block, _ := aes.NewCipher(dk)
	g, _ := cipher.NewGCM(block)
	nonce := make([]byte, g.NonceSize())
	rand.Read(nonce)
	e := envelope{V: 1, Key: w.Seal(base64.StdEncoding.EncodeToString(dk)), Nonce: nonce, Data: g.Seal(nil, nonce, []byte(plain), aad(destID, kind))}
	return json.Marshal(e)
}

func openSecret(w Wrapper, destID int64, kind string, sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return "", errors.New("no secret stored")
	}
	var e envelope
	if err := json.Unmarshal(sealed, &e); err != nil || e.V != 1 {
		return "", errors.New("the stored secret could not be read")
	}
	b64, err := w.Open(e.Key)
	if err != nil {
		return "", errors.New("the instance key does not open this secret")
	}
	dk, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(dk) != 32 {
		return "", errors.New("the stored secret could not be read")
	}
	block, _ := aes.NewCipher(dk)
	g, _ := cipher.NewGCM(block)
	plain, err := g.Open(nil, e.Nonce, e.Data, aad(destID, kind))
	if err != nil {
		return "", errors.New("the stored secret does not belong to this destination")
	}
	return string(plain), nil
}
