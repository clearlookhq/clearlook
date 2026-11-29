// Package wordpress ships the WordPress plugin inside the binary, so every install serves its
// own copy with its address already filled in (GET /downloads/wordpress.zip).
package wordpress

import (
	"archive/zip"
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"strings"
	"time"
)

//go:embed all:platform-analytics
var files embed.FS

// Dir is the plugin's folder name inside the zip, and so in wp-content/plugins.
const Dir = "platform-analytics"

// Zip builds the plugin with host.php naming this install, so Connect needs no typing.
func Zip(host string) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	add := func(name string, body []byte) error {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: stamp})
		if err != nil {
			return err
		}
		_, err = w.Write(body)
		return err
	}
	err := fs.WalkDir(files, Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(p, "/host.php") || strings.Contains(p, "/zz-") || strings.HasPrefix(d.Name(), ".") {
			return err
		}
		b, err := files.ReadFile(p)
		if err != nil {
			return err
		}
		return add(p, b)
	})
	if err != nil {
		return nil, err
	}
	host = strings.TrimSuffix(host, "/")
	php := fmt.Sprintf("<?php\n// Made by %[1]s for this download: Connect starts from this address.\ndefined( 'ABSPATH' ) || exit;\nif ( ! defined( 'PLATFORM_ANALYTICS_HOST' ) ) {\n\tdefine( 'PLATFORM_ANALYTICS_HOST', %[2]s );\n}\n", host, phpString(host))
	if err := add(Dir+"/host.php", []byte(php)); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// phpString quotes s as a single-quoted PHP string.
func phpString(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}
