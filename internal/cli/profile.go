// Package cli is the command line side of the binary (PRD 41.4.2): platform login, logout,
// profiles, init and verify. It signs in with the install's own OAuth server (a browser on this
// machine, or a device code anywhere else) and asks the same MCP tools an AI app would, so the
// terminal, the chat and the dashboard all read one answer.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Profile is one install this machine is signed in to.
type Profile struct {
	Host     string    `json:"host"`
	ClientID string    `json:"client_id"`
	Access   string    `json:"access_token"`
	Refresh  string    `json:"refresh_token"`
	Expires  time.Time `json:"expires_at"`
	Project  string    `json:"project,omitempty"` // the project init picked, for verify
}

type store struct {
	Current  string              `json:"current"`
	Profiles map[string]*Profile `json:"profiles"`
}

// configPath: ~/.config/clearlook/cli.json (or the OS's own place), readable by its owner only
func configPath() (string, error) {
	if p := os.Getenv("PLATFORM_CLI_CONFIG"); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "clearlook", "cli.json"), nil
}

func load() (*store, error) {
	s := &store{Profiles: map[string]*Profile{}}
	p, err := configPath()
	if err != nil {
		return s, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, s); err != nil {
		return s, fmt.Errorf("%s could not be read: %w", p, err)
	}
	if s.Profiles == nil {
		s.Profiles = map[string]*Profile{}
	}
	return s, nil
}

func (s *store) save() error {
	p, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (s *store) hosts() []string {
	var out []string
	for h := range s.Profiles {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

// normHost turns "stats.example.com" or "https://stats.example.com/" into "https://stats.example.com"
func normHost(h string) (string, error) {
	h = strings.TrimSpace(h)
	if h == "" {
		return "", errors.New("no server address")
	}
	if !strings.Contains(h, "://") {
		scheme := "https://"
		if strings.HasPrefix(h, "localhost") || strings.HasPrefix(h, "127.0.0.1") {
			scheme = "http://"
		}
		h = scheme + h
	}
	u, err := url.Parse(h)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", fmt.Errorf("%q is not a server address, like stats.example.com", h)
	}
	if u.Scheme == "http" && !isLoopbackHost(u.Hostname()) {
		return "", fmt.Errorf("%s must use https", u.Host)
	}
	return u.Scheme + "://" + u.Host + strings.TrimSuffix(u.Path, "/"), nil
}

func isLoopbackHost(h string) bool {
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || strings.HasSuffix(h, ".localhost")
}
