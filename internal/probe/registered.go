package probe

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// Registered is when a site's own domain was first registered; see Domain
func Registered(ctx context.Context, host string) time.Time {
	from, _ := Domain(ctx, host)
	return from
}

// Domain is when a site's own domain was first registered and when it runs out, from its registry
// (RDAP); zero when the registry doesn't say, or the site lives on someone else's domain
// (shop.vercel.app).
func Domain(ctx context.Context, host string) (from, to time.Time) {
	domain, err := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(host))
	if err != nil {
		return
	}
	if _, icann := publicsuffix.PublicSuffix(domain); !icann {
		return
	}
	base, err := rdapBase(ctx, domain[strings.LastIndex(domain, ".")+1:])
	if err != nil || base == "" {
		return
	}
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(base, "/")+"/domain/"+url.PathEscape(domain), nil)
	if err != nil {
		return
	}
	req.Header.Set("Accept", "application/rdap+json")
	req.Header.Set("User-Agent", UserAgent)
	res, err := registry.Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	var doc struct {
		Events []struct {
			Action string `json:"eventAction"`
			Date   string `json:"eventDate"`
		} `json:"events"`
	}
	json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&doc)
	for _, e := range doc.Events {
		switch t, _ := time.Parse(time.RFC3339, e.Date); e.Action {
		case "registration":
			from = t
		case "expiration":
			to = t
		}
	}
	return
}
