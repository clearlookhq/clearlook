package links

import (
	"bytes"
	"crypto/sha1"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

/* ─────────────────────────────────────────────────────────
 * BRANCH AND APPSFLYER ONELINK, IN (Deep Links PRD A10, DL-40)
 *   Each file becomes rows in Google's Firebase columns, so the one
 *   importer (importFDL) brings them in: same short names, domains
 *   that only the vendor can serve move to the app's domain, custom
 *   domains stay, and the places links send people are allowed.
 *
 *   Branch    a Quick Links CSV or JSON Lines, or a list of long links
 *             (https://x.app.link/?$desktop_url=…). Link data keys:
 *             $canonical_url, $desktop_url, $fallback_url, $ios_url,
 *             $android_url, $ipad_url, $deeplink_path, $og_*, ~channel,
 *             ~feature, ~campaign, ~stage, alias. Keys of the app's own
 *             (coupon=…) go on the page address as query parameters,
 *             where branchParams in the SDKs gives them back.
 *   OneLink   a CSV of links, or long links (brand.onelink.me/AbCd?…).
 *             pid, c, af_channel, af_adset, af_ad, af_dp, af_web_dp,
 *             af_ios_url, af_android_url, af_og_*, deep_link_value,
 *             deep_link_sub1-10, af_sub1-5.
 *   The names come from each vendor's documented link parameters, not
 *   from a real export: headers match loosely, and anything unknown is
 *   reported, never guessed.
 * ───────────────────────────────────────────────────────── */

const (
	vendorBranch  = "branch"
	vendorOneLink = "onelink"
)

// elsewhere: a domain only its vendor can serve, so its links move to one of the project's.
// The answer names the vendor.
func elsewhere(h string) string {
	switch {
	case googleHost(h):
		return "Google"
	case strings.HasSuffix(h, ".app.link") || strings.HasSuffix(h, ".test-app.link"):
		return "Branch"
	case strings.HasSuffix(h, ".onelink.me"):
		return "AppsFlyer"
	}
	return ""
}

// branch control keys that say nothing about where a link goes; dropped
var branchDropped = map[string]bool{"$one_time_use": true, "$match_duration": true, "$always_deeplink": true, "$ios_redirect_timeout": true,
	"$android_redirect_timeout": true, "$web_only": true, "$ios_passive_deepview": true, "$android_passive_deepview": true, "$desktop_web_only": true,
	"$mobile_web_only": true, "$ios_nativelink": true, "$android_nativelink": true, "$keywords": true, "$content_type": true, "$og_type": true,
	"$og_app_id": true, "$og_video": true, "$og_url": true, "$og_image_width": true, "$og_image_height": true, "$twitter_card": true,
	"$twitter_title": true, "$twitter_description": true, "$twitter_image_url": true, "$twitter_site": true, "$twitter_app_country": true,
	"$twitter_player": true, "$twitter_player_width": true, "$twitter_player_height": true, "$blackberry_url": true, "$windows_phone_url": true,
	"$after_click_url": true, "$afterclick_desktop_url": true, "$ios_url_xx": true, "$ios_wechat_url": true, "$ios_weibo_url": true,
	"$android_wechat_url": true, "$android_weibo_url": true, "$publicly_indexable": true, "$locally_indexable": true, "$exp_date": true,
	"$ios_deepview": true, "$android_deepview": true, "$desktop_deepview": true, "$journeys_icon_image_url": true, "$uri_redirect_mode": true}

// onelink control keys that say nothing about where a link goes; dropped
var oneLinkDropped = map[string]bool{"is_retargeting": true, "af_force_deeplink": true, "af_r": true, "af_click_lookback": true, "af_viewthrough_lookback": true,
	"af_reengagement_window": true, "af_siteid": true, "af_sub_siteid": true, "af_prt": true, "af_cost_model": true, "af_cost_value": true,
	"af_cost_currency": true, "clickid": true, "af_ip": true, "af_ua": true, "af_lang": true, "af_ref": true, "af_c_id": true, "af_adset_id": true,
	"af_ad_id": true, "af_ad_type": true, "af_channel_id": true, "af_xp": true, "af_js_web": true, "af_ss_ui": true, "af_ss_ver": true, "af_param_forwarding": true,
	"af_banner": true, "af_qr": true, "af_android_store_csl": true, "af_ios_store_cpp": true, "af_pmod_lookback_window": true, "af_dp_fallback": true}

// what a dashboard export carries besides the link itself: counts and names, never link data
var exportOnly = map[string]bool{"url": true, "shorturl": true, "shortlink": true, "link": true, "linkurl": true, "branchlink": true, "onelink": true,
	"onelinkurl": true, "longurl": true, "longlink": true, "alias": true, "domain": true, "id": true, "type": true, "linktype": true, "created": true,
	"createdat": true, "creationdate": true, "creationtimestamp": true, "date": true, "updated": true, "updatedat": true, "lastmodified": true,
	"clicks": true, "totalclicks": true, "installs": true, "opens": true, "reopens": true, "reinstalls": true, "conversions": true, "revenue": true,
	"events": true, "title": true, "name": true, "linkname": true, "marketingtitle": true, "createdby": true, "owner": true, "status": true,
	"archived": true, "archivedstatus": true, "tags": true, "templateid": true, "template": true, "onelinkid": true, "shortlinkid": true,
	"channel": true, "campaign": true, "feature": true, "stage": true, "mediasource": true, "app": true, "appid": true}

// rawRow is one row with its headers as written (lower case, trimmed)
type rawRow map[string]string

func (r rawRow) get(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(r[k]); v != "" {
			return v
		}
	}
	// the same header written another way: "Short URL", "short_url"
	for _, k := range keys {
		ck := colKey(k)
		for h, v := range r {
			if colKey(h) == ck && strings.TrimSpace(v) != "" && !strings.HasPrefix(h, "$") && !strings.HasPrefix(h, "~") {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

// readRaw reads a CSV or JSON Lines file keeping the headers as written. A file of bare links,
// one a line, comes back as rows with only "url".
func readRaw(b []byte) ([]rawRow, []string, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	t := bytes.TrimSpace(b)
	if len(t) == 0 {
		return nil, nil, nil
	}
	if t[0] == '{' || t[0] == '[' {
		var list []map[string]any
		if t[0] == '[' {
			if err := json.Unmarshal(t, &list); err != nil {
				return nil, nil, fmt.Errorf("it isn't JSON")
			}
		} else {
			dec := json.NewDecoder(bytes.NewReader(t))
			for dec.More() {
				var m map[string]any
				if err := dec.Decode(&m); err != nil {
					return nil, nil, fmt.Errorf("line %d isn't JSON", len(list)+1)
				}
				list = append(list, m)
			}
		}
		seen := map[string]bool{}
		var head []string
		var rows []rawRow
		for _, m := range list {
			row := rawRow{}
			flat(m, row, "")
			for k := range row {
				if !seen[k] {
					seen[k] = true
					head = append(head, k)
				}
			}
			rows = append(rows, row)
		}
		sort.Strings(head)
		return rows, head, nil
	}
	first := string(t)
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	if strings.HasPrefix(strings.TrimSpace(first), "https://") || strings.HasPrefix(strings.TrimSpace(first), "http://") {
		var rows []rawRow
		for _, line := range strings.Split(string(t), "\n") {
			if line = strings.TrimSpace(strings.Trim(strings.TrimSpace(line), `",`)); line != "" {
				rows = append(rows, rawRow{"url": line})
			}
		}
		return rows, []string{"url"}, nil
	}
	c := csv.NewReader(bytes.NewReader(t))
	c.FieldsPerRecord = -1
	c.LazyQuotes = true
	recs, err := c.ReadAll()
	if err != nil || len(recs) == 0 {
		return nil, nil, fmt.Errorf("it isn't a CSV file")
	}
	head := make([]string, len(recs[0]))
	for i, h := range recs[0] {
		head[i] = strings.ToLower(strings.TrimSpace(h))
	}
	var rows []rawRow
	for _, rec := range recs[1:] {
		row := rawRow{}
		for i, v := range rec {
			if i < len(head) && head[i] != "" {
				row[head[i]] = unsafeCell(strings.TrimSpace(v))
			}
		}
		rows = append(rows, row)
	}
	return rows, head, nil
}

// flat: Branch's API answers {"url": …, "data": {"$desktop_url": …}}; the data's keys join the row
func flat(m map[string]any, row rawRow, _ string) {
	for k, v := range m {
		lk := strings.ToLower(strings.TrimSpace(k))
		switch x := v.(type) {
		case nil:
		case map[string]any:
			flat(x, row, lk)
		case []any:
			parts := make([]string, 0, len(x))
			for _, p := range x {
				parts = append(parts, fmt.Sprint(p))
			}
			row[lk] = strings.Join(parts, ",")
		case float64:
			row[lk] = strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", x), "0"), ".")
		default:
			row[lk] = fmt.Sprint(x)
		}
	}
}

// vendorOf says whose links a file holds, from its headers and its first links: "" for Firebase's
// or Clearlook's own
func vendorOf(head []string, rows []rawRow) string {
	b, o := 0, 0
	for _, h := range head {
		switch {
		case strings.HasPrefix(h, "$") || strings.HasPrefix(h, "~"):
			b++
		case h == "pid" || h == "af_dp" || h == "af_web_dp" || h == "deep_link_value" || h == "af_ios_url" || h == "af_android_url" || h == "af_channel":
			o++
		}
	}
	for i, r := range rows {
		if i == 20 {
			break
		}
		h := hostOf(shortOf(r))
		switch elsewhere(h) {
		case "Branch":
			b += 2
		case "AppsFlyer":
			o += 2
		}
	}
	switch {
	case b == 0 && o == 0:
		return ""
	case b >= o:
		return vendorBranch
	}
	return vendorOneLink
}

func shortOf(r rawRow) string {
	return r.get("url", "short url", "short link", "link url", "branch link", "onelink url", "onelink", "long url", "long link")
}

// stableSlug: a short name for a link that had none of its own (a long link), the same every import
func stableSlug(prefix, s string) string {
	h := sha1.Sum([]byte(s))
	return prefix + fmt.Sprintf("%x", h[:5])
}

// appPath: where an app's own address (myapp://product/42, product/42, /product/42) points, as a path
func appPath(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if i := strings.Index(v, "://"); i > 0 {
		if u, err := url.Parse(v); err == nil {
			if u.Scheme == "https" || u.Scheme == "http" {
				return u.EscapedPath()
			}
			p := u.Host + u.EscapedPath()
			if u.RawQuery != "" {
				p += "?" + u.RawQuery
			}
			v = p
		}
	}
	return "/" + strings.TrimLeft(v, "/")
}

// destination: the page the link opens on the web, with the app's path when it has its own, and
// the link's own data as query parameters. ok is false with what's missing.
func destination(web, path string, data url.Values) (dest, desktop string, missing string) {
	if !httpsURL(web) && !strings.HasPrefix(web, "http://") {
		return "", "", "web"
	}
	u, err := url.Parse(web)
	if err != nil || u.Host == "" {
		return "", "", "web"
	}
	desktop = web
	if path != "" {
		p, q, _ := strings.Cut(path, "?")
		u.Path, u.RawPath = "", ""
		if pu, err := url.Parse(p); err == nil {
			u.Path, u.RawPath = pu.Path, pu.RawPath
		}
		u.RawQuery = q
		u.Fragment = ""
	}
	if len(data) > 0 {
		q := u.Query()
		keys := make([]string, 0, len(data))
		for k := range data {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if q.Get(k) == "" {
				q.Set(k, data.Get(k))
			}
		}
		u.RawQuery = q.Encode()
	}
	dest = u.String()
	if dest == desktop {
		desktop = ""
	}
	return dest, desktop, ""
}

// vendorProblem: a row that can't come in, and why
type vendorProblem struct {
	link, code, msg, field string
}

// vendorRows turns Branch or OneLink rows into Google's Firebase columns (keyed by colKey), each
// marked with its vendor. web is the page for links that name none (Branch's default fallback,
// OneLink's af_web_dp on the template). dropped counts the keys left behind, by name.
func vendorRows(vendor string, rows []rawRow, web string) (out []map[string]string, probs []vendorProblem, dropped map[string]int) {
	dropped = map[string]int{}
	for _, r := range rows {
		short := shortOf(r)
		u, _ := url.Parse(short)
		row := rawRow{}
		for k, v := range r {
			row[k] = v
		}
		host, slug := "", ""
		if u != nil {
			host = strings.ToLower(u.Hostname())
			slug = strings.Trim(u.Path, "/")
			// a long link carries its data in the address; the row's own columns win
			for k, vs := range u.Query() {
				lk := strings.ToLower(k)
				if len(vs) > 0 && strings.TrimSpace(row[lk]) == "" {
					row[lk] = vs[0]
				}
			}
		}
		if d := row.get("domain"); d != "" {
			host = strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(d, "https://"), "http://"))
			host = strings.TrimSuffix(host, "/")
		}
		if a := row.get("alias"); a != "" {
			slug = strings.Trim(a, "/")
		}
		if host == "" {
			probs = append(probs, vendorProblem{short, "invalid_row", "A row needs its link (the url column, like https://yourapp.app.link/abc).", "url"})
			continue
		}
		fdl := map[string]string{"vendor": vendor, "archivedstatus": row.get("archived", "archived status", "status")}
		if t := row.get("created", "created at", "creation date", "creation timestamp", "date"); t != "" {
			fdl["creationtimestamp"] = t
		}
		data := url.Values{}
		var webURL, path string
		switch vendor {
		case vendorBranch:
			if slug == "" {
				slug = stableSlug("b-", short)
			}
			webURL = first(row["$canonical_url"], row["$desktop_url"], row["$fallback_url"], web)
			path = appPath(first(row["$deeplink_path"], row["$android_deeplink_path"], row["$ios_deeplink_path"]))
			put := func(col, key string) {
				if v := strings.TrimSpace(row[key]); v != "" {
					fdl[col] = v
				}
			}
			put("afl", "$android_url")
			put("ifl", "$ios_url")
			put("ipfl", "$ipad_url")
			put("st", "$og_title")
			put("sd", "$og_description")
			put("si", "$og_image_url")
			put("utmsource", "~channel")
			put("utmmedium", "~feature")
			put("utmcampaign", "~campaign")
			put("utmcontent", "~stage")
			if fdl["utmsource"] == "" {
				put("utmsource", "channel")
			}
			if fdl["utmcampaign"] == "" {
				put("utmcampaign", "campaign")
			}
			if fdl["utmmedium"] == "" {
				put("utmmedium", "feature")
			}
			if v := strings.TrimSpace(row["$desktop_url"]); v != "" && v != webURL {
				fdl["ofl"] = v
			}
			fdl["linkname"] = first(row["$marketing_title"], row.get("title", "name", "link name", "marketing title"))
			for k, v := range row {
				v = strings.TrimSpace(v)
				switch {
				case v == "":
				case strings.HasPrefix(k, "$") || strings.HasPrefix(k, "~") || strings.HasPrefix(k, "+"):
					known := map[string]bool{"$canonical_url": true, "$desktop_url": true, "$fallback_url": true, "$deeplink_path": true,
						"$android_deeplink_path": true, "$ios_deeplink_path": true, "$android_url": true, "$ios_url": true, "$ipad_url": true,
						"$og_title": true, "$og_description": true, "$og_image_url": true, "~channel": true, "~feature": true, "~campaign": true,
						"~stage": true, "$marketing_title": true}
					if !known[k] {
						dropped[k]++
					}
				case exportOnly[colKey(k)]:
				default:
					data.Set(k, v) // the app's own data, like coupon
				}
			}
		case vendorOneLink:
			parts := strings.Split(slug, "/")
			if len(parts) < 2 || parts[len(parts)-1] == "" {
				// a long link: the template's ID alone, its data in the query
				slug = strings.Trim(slug, "/")
				if slug == "" {
					slug = "ol"
				}
				slug += "/" + stableSlug("", short)
			}
			webURL = first(row["af_web_dp"], web)
			path = appPath(row["af_dp"])
			put := func(col, key string) {
				if v := strings.TrimSpace(row[key]); v != "" {
					fdl[col] = v
				}
			}
			put("afl", "af_android_url")
			put("ifl", "af_ios_url")
			put("st", "af_og_title")
			put("sd", "af_og_description")
			put("si", "af_og_image")
			put("utmsource", "pid")
			put("utmcampaign", "c")
			put("utmmedium", "af_channel")
			put("utmcontent", "af_adset")
			put("utmterm", "af_ad")
			if fdl["utmsource"] == "" {
				fdl["utmsource"] = row.get("media source", "mediasource")
			}
			if fdl["utmcampaign"] == "" {
				fdl["utmcampaign"] = row.get("campaign")
			}
			fdl["linkname"] = row.get("title", "name", "link name")
			for k, v := range row {
				v = strings.TrimSpace(v)
				switch {
				case v == "":
				case k == "deep_link_value" || strings.HasPrefix(k, "deep_link_sub") || strings.HasPrefix(k, "af_sub"):
					data.Set(k, v)
				case map[string]bool{"af_web_dp": true, "af_dp": true, "af_android_url": true, "af_ios_url": true, "af_og_title": true,
					"af_og_description": true, "af_og_image": true, "pid": true, "c": true, "af_channel": true, "af_adset": true, "af_ad": true}[k]:
				case oneLinkDropped[k] || strings.HasPrefix(k, "af_"):
					dropped[k]++
				case exportOnly[colKey(k)]:
				default:
					data.Set(k, v)
				}
			}
		}
		dest, desktop, missing := destination(webURL, path, data)
		if missing != "" {
			probs = append(probs, vendorProblem{short, "web_needed", "This link names no web page. Give the page for links that name none (Branch's default fallback URL, or the OneLink template's web page; web in the API, --web in the CLI), then run the import again.", "web"})
			continue
		}
		fdl["link"] = dest
		if desktop != "" && fdl["ofl"] == "" && vendor == vendorOneLink {
			fdl["ofl"] = desktop
		}
		fdl["shortlink"] = "https://" + host + "/" + slug
		for k, v := range fdl {
			if v == "" {
				delete(fdl, k)
			}
		}
		out = append(out, fdl)
	}
	return out, probs, dropped
}
