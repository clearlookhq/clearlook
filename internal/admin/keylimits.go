package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/clearlookhq/clearlook/internal/capture"
)

/* Limits on a write key (Databuddy parity, security settings): the websites it may be used from
 * (allowed origins, with wildcards: https://*.example.com or *.example.com) and, for a key used
 * from a server, the addresses it may send from (IPs or CIDR ranges). Empty lists accept any.
 * Capture reads keys again within a minute. */

func (a *API) limitKey(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid, kid := intPath(r, "id"), intPath(r, "kid")
	var in struct {
		Origins []string `json:"allowed_origins"`
		IPs     []string `json:"allowed_ips"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&in) != nil || len(in.Origins) > 100 || len(in.IPs) > 100 {
		send(w, 400, bad("invalid_body", "Send up to 100 origins and 100 addresses."))
		return
	}
	origins := []string{}
	for _, o := range in.Origins {
		o = strings.TrimSuffix(strings.TrimSpace(o), "/")
		if o == "" {
			continue
		}
		host := o
		if s, h, ok := strings.Cut(o, "://"); ok {
			if s != "https" && s != "http" {
				send(w, 400, map[string]string{"code": "invalid_origin", "field": "allowed_origins", "message": o + " isn't a website address. Use https://shop.example.com or *.shop.example.com."})
				return
			}
			host = h
		}
		bare := strings.TrimPrefix(host, "*.")
		if u, err := url.Parse("https://" + bare); err != nil || u.Host != bare || bare == "" || strings.Contains(bare, "*") || !strings.Contains(bare, ".") && !strings.HasPrefix(bare, "localhost") {
			send(w, 400, map[string]string{"code": "invalid_origin", "field": "allowed_origins", "message": o + " isn't a website address. Use https://shop.example.com or *.shop.example.com."})
			return
		}
		origins = append(origins, o)
	}
	ips := []string{}
	for _, x := range in.IPs {
		x = strings.TrimSpace(x)
		if x == "" {
			continue
		}
		p, err := capture.ParseIPRule(x)
		if err != nil {
			send(w, 400, map[string]string{"code": "invalid_ip", "field": "allowed_ips", "message": x + " isn't an address or range. Use 203.0.113.7 or 203.0.113.0/24."})
			return
		}
		ips = append(ips, p.String())
	}
	enc := func(l []string) any {
		if len(l) == 0 {
			return nil
		}
		b, _ := json.Marshal(l)
		return string(b)
	}
	res, err := a.db().ExecContext(ctx, `UPDATE api_keys SET allowed_origins = ?, allowed_ips = ? WHERE id = ? AND project_id = ? AND kind = 'write' AND revoked_at IS NULL`,
		enc(origins), enc(ips), kid, pid)
	if n, _ := res.RowsAffected(); err != nil || n != 1 {
		send(w, 404, bad("not_found", "That key does not exist."))
		return
	}
	audit("write_key_limited", "project_id", pid, "key_id", kid, "origins", len(origins), "addresses", len(ips), "by", a.who(r).UserID)
	send(w, 200, map[string]any{"allowed_origins": origins, "allowed_ips": ips})
}
