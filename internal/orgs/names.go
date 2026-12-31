package orgs

import (
	"regexp"
	"strings"
)

// handle is the registry handle that starts most descriptions: "COMCAST-7922", "AMAZON-02", "AS11172"
var handle = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.\-]*$`)

// Clean turns an AS description into an organisation's name: "SHELL-AS - Shell Information
// Technology International B.V." → "Shell Information Technology International B.V.";
// "UNI2-AS Orange Espagne SA" → "Orange Espagne SA". A bare handle ("RCN-AS") is kept, less its -AS.
func Clean(desc string) string {
	d := strings.TrimSpace(desc)
	if d == "" || strings.EqualFold(d, "Not routed") {
		return ""
	}
	if i := strings.Index(d, " - "); i > 0 && (handle.MatchString(d[:i]) || strings.EqualFold(d[:i], strings.TrimSpace(d[i+3:]))) {
		d = strings.TrimSpace(d[i+3:])
	} else if i := strings.IndexByte(d, ' '); i > 0 && handle.MatchString(d[:i]) && handleLike(d[:i], d[i+1:]) {
		d = strings.TrimSpace(d[i+1:])
	} else if handle.MatchString(d) {
		for _, s := range []string{"-AS", "_AS", "-ASN", "-NET"} {
			d = strings.TrimSuffix(d, s)
		}
	}
	// a trailing country ("Acme Ltd, GB") adds nothing
	if n := len(d); n > 4 && d[n-4] == ',' && d[n-3] == ' ' && d[n-2] >= 'A' && d[n-2] <= 'Z' && d[n-1] >= 'A' && d[n-1] <= 'Z' {
		d = d[:n-4]
	}
	if len(d) > 120 {
		d = d[:120]
	}
	d = strings.TrimSpace(d)
	if len(d) < 4 || personLike(d) {
		return "" // "DG", "Adam", "Jakob Riepler": not an organisation's name
	}
	return d
}

// organisation words: a name with one of these is a body, not a person
var orgWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`ltd limited llc llp lp inc incorporated corp corporation co company companies gmbh ag kg mbh se sa sas sarl srl spa bv nv oy ab as asa aps a s jsc pjsc ojsc cjsc ooo pty plc pte bhd sdn kk tbk pt cv ltda eireli me
		group holding holdings partners associates trust foundation fund bank banco banque capital investment investments insurance assurance
		university universitas universidad universidade universit college school schools academy institute institut institution education research library museum
		hospital health healthcare clinic medical care pharma
		city county state province district municipality municipal council government ministry department federal national public authority agency office court police army navy
		services service solutions systems technologies technology tech software consulting logistics energy power water airlines airport media design studio labs`) {
		orgWords[w] = true
	}
}

// personLike is two or three capitalised words and nothing that marks an organisation ("Jakob Riepler")
func personLike(name string) bool {
	ws := strings.Fields(name)
	if len(ws) < 2 || len(ws) > 3 {
		return false
	}
	for _, w := range ws {
		lw := strings.ToLower(strings.Trim(w, ".,()\"'"))
		if orgWords[lw] {
			return false
		}
		r := []rune(w)
		if len(r) < 2 || r[0] < 'A' || r[0] > 'Z' {
			return false
		}
		for _, c := range r[1:] {
			if !(c >= 'a' && c <= 'z') && c != '-' && c != '.' {
				return false // "MSTAR", "eCall", numbers: not a person's name
			}
		}
	}
	return true
}

// handleLike says whether the first word of "HANDLE Name of org" is a registry handle rather than
// the name's own first word: all capitals ("UNI2-AS"), all small letters ("navicosoft"), with a
// hyphen ("HDiT-AS"), or the rest's first word run together ("Kalevafi Kaleva")
func handleLike(first, rest string) bool {
	if strings.TrimSpace(rest) == "" {
		return false
	}
	if strings.ToUpper(first) == first || strings.ToLower(first) == first || strings.Contains(first, "-") {
		return true
	}
	next := strings.ToLower(strings.Fields(rest)[0])
	return len(next) >= 3 && strings.HasPrefix(strings.ToLower(first), next)
}

// words that mark a network everyone shares: home and mobile internet, carriers, hosting, clouds,
// content networks, VPNs and relays. A visitor on one of these is a person at home or a server,
// never a named organisation.
var shared = []string{
	"telecom", "telekom", "telecomunica", "telecommunica", "telefonica", "telefónica", "telco", "telmex", "telenet",
	"mobile", "mobil ", "cellular", "wireless", "broadband", "cable", "communication", "network", "fibra", "wifi", "wisp", "provedor", "multimedia", "comunicaç", "comunicac", "kommunikation",
	"internet", "isp ", "dsl", "fiber", "fibre", "5g ", "4g ", "lte ", "backbone", "satellite",
	"hosting", "host", "datacenter", "data center", "datacentre", "data centre", "colocation", "cloud", "server", "vps ",
	"cdn", "vpn", "proxy", "relay", "anycast", "network service", "net service",
	// carriers and providers by name
	"comcast", "charter comm", "spectrum", "verizon", "at&t", "att ", "t mobile", "tmobile", "sprint", "cox ", "centurylink", "lumen",
	"level 3", "level3", "cogent", "gtt ", "ntt ", "zayo", "hurricane electric", "frontier", "windstream", "rcn ", "mediacom",
	"altice", "optimum", "suddenlink", "wow ", "starlink", "spacex", "hughes", "viasat",
	"rogers", "bell canada", "shaw ", "videotron", "telus", "orange", "vodafone", "o2 ", "ee limited", "british telecom",
	"sky uk", "virgin media", "talktalk", "plusnet", "hyperoptic", "swisscom", "kpn ", "proximus", "telia", "telenor",
	"tele2", "free sas", "sfr ", "bouygues", "iliad", "fastweb", "tim s p a", "wind tre", "movistar", "claro ", "tigo ",
	"telstra", "optus", "tpg ", "aapt", "spark new zealand", "jio ", "reliance jio", "bharti", "airtel", "bsnl",
	"mtn", "globacom", "glo ", "9mobile", "emerging markets", "etisalat", "safaricom", "spectranet", "smile comm",
	"ipnx", "swift networks", "mainone", "rain ", "vodacom", "cell c ", "telkom", "maroc", "ooredoo", "zain ", "stc ",
	"chinanet", "china mobile", "chinamobile", "china unicom", "unicom", "china telecom", "chinatelecom", "cncgroup", "rostelecom",
	"mts ", "beeline", "megafon", "kyivstar", "viettel", "vnpt", "fpt ", "pldt", "globe telecom", "smart comm", "indosat",
	"telkomsel", "true internet", "ais ", "singtel", "starhub", "m1 ", "kt corp", "korea telecom", "sk broadband",
	"lg uplus", "kddi", "softbank", "ocn ", "biglobe", "so net", "hinet", "chunghwa", "pccw", "hkt ", "hgc ",
	// clouds, hosts and content networks
	"amazon", "aws ", "google", "microsoft", "azure", "apple", "icloud", "akamai", "cloudflare", "fastly", "edgecast",
	"limelight", "stackpath", "bunny", "digitalocean", "digital ocean", "linode", "vultr", "choopa",
	"ovh ", "hetzner", "contabo", "scaleway", "online sas", "leaseweb", "m247", "datacamp", "hostinger", "godaddy",
	"ionos", "1&1", "strato", "bluehost", "namecheap", "oracle", "alibaba", "aliyun", "tencent", "baidu",
	"huawei cloud", "ucloud", "kingsoft", "rackspace", "softlayer", "ibm cloud", "equinix", "zscaler", "netskope",
	"nordvpn", "expressvpn", "surfshark", "mullvad", "private internet", "proton", "packethub", "tzulo", "quadranet",
	"psychz", "sharktech", "colocrossing", "hivelocity", "liquid web", "inmotion", "a2 hosting",
	"facebook", "meta platforms",
}

// Excluded says whether an AS description is a shared network (see shared). Words match from the
// start of a word ("cloud" finds "Cloudflare", "colocation" never finds "Colorado"); a trailing
// space in the list means the whole word ("isp " never finds "Dispatch").
func Excluded(desc string) bool {
	d := words(desc)
	for _, w := range sharedWords {
		if strings.Contains(d, w) {
			return true
		}
	}
	// small providers name themselves …net or net…: "Palemnet", "DOLJNET", "NETeter"
	for _, w := range strings.Fields(d) {
		if len(w) > 4 && (strings.HasSuffix(w, "net") || strings.HasPrefix(w, "net")) {
			return true
		}
	}
	return false
}

var nonWord = regexp.MustCompile(`[^a-z0-9&]+`)

func words(s string) string {
	return " " + strings.TrimSpace(nonWord.ReplaceAllString(strings.ToLower(s), " ")) + " "
}

var sharedWords = func() []string {
	out := make([]string, 0, len(shared))
	for _, w := range shared {
		n := " " + strings.TrimSpace(nonWord.ReplaceAllString(strings.ToLower(w), " "))
		if strings.HasSuffix(w, " ") {
			n += " "
		}
		out = append(out, n)
	}
	return out
}()

// europe is where the company view stays off unless the site also turns it on: the EU, the EEA,
// the UK and Switzerland
var europe = map[string]bool{
	"AT": true, "BE": true, "BG": true, "HR": true, "CY": true, "CZ": true, "DK": true, "EE": true, "FI": true, "FR": true,
	"DE": true, "GR": true, "HU": true, "IE": true, "IT": true, "LV": true, "LT": true, "LU": true, "MT": true, "NL": true,
	"PL": true, "PT": true, "RO": true, "SK": true, "SI": true, "ES": true, "SE": true, "IS": true, "LI": true, "NO": true,
	"GB": true, "CH": true,
}

// Europe says whether a country is in the EU, EEA, UK or Switzerland ("" counts: unknown is treated as Europe)
func Europe(country string) bool {
	return country == "" || europe[strings.ToUpper(country)]
}
