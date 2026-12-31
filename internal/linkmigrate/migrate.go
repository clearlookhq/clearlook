// Package linkmigrate moves an app's code from Firebase Dynamic Links, Branch or AppsFlyer OneLink
// to Clearlook (Deep Links PRD A10, DL-40). It is plain code with no network and no model: the CLI
// (`platform links migrate`) reads the app's files, rewrites them and opens a pull request; the
// MCP tool plan_link_migration answers a coding agent with the same rewrite for the files it sends.
//
// A call is rewritten only when Clearlook has the same call with the same shape:
//
//	Flutter       firebase_dynamic_links becomes package:clearlook/firebase.dart, which has
//	              Firebase's names and shapes (FirebaseDynamicLinks.instance, getInitialLink,
//	              onLink, buildShortLink(DynamicLinkParameters(…)), PendingDynamicLinkData.link),
//	              and a page.link uriPrefix becomes the app's Clearlook domain;
//	              FlutterBranchSdk.listSession() / initSession(), getLatestReferringParams(),
//	              setIdentity(), init() (Clearlook.init takes its place)
//	React Native  dynamicLinks().getInitialLink() / onLink() / buildShortLink() / buildLink(), a
//	              page.link domainUriPrefix too; branch.subscribe(cb), getLatestReferringParams(),
//	              setIdentity()
//
// Anything else (building links in code, native iOS and Android calls, AppsFlyer's SDK) is listed by
// file and line with the exact change to make. A file with any such call is left as it is, so the
// app still builds: the old SDK stays until the last call is gone, and only then is it removed.
//
// Firebase Auth code that leans on Dynamic Links (dynamicLinkDomain, handleCodeInApp with no
// linkDomain, email link sign-in, page.link /__/auth intent filters, Auth SDKs too old for
// linkDomain) is listed the same way in Result.Auth; see auth.go.
package linkmigrate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// SDK versions the rewritten code needs (the Firebase and Branch shapes came in 0.0.3)
const (
	DartVersion = "^0.0.3"
	RNVersion   = "^0.0.3"
)

const (
	Firebase = "firebase"
	Branch   = "branch"
	OneLink  = "onelink"
)

// Names are what people call each.
var Names = map[string]string{Firebase: "Firebase Dynamic Links", Branch: "Branch", OneLink: "AppsFlyer OneLink"}

// File is one of the app's files, its path relative to the app's folder with forward slashes.
type File struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// Use is one call to the old SDK.
type Use struct {
	File  string `json:"file"`
	Line  int    `json:"line"`
	From  string `json:"from"`            // firebase | branch | onelink
	Code  string `json:"code"`            // the line as written
	Auto  bool   `json:"auto"`            // rewritten
	Check bool   `json:"check,omitempty"` // the line stays as it is; check what Fix says
	Fix   string `json:"fix,omitempty"`
}

// Change is a file the migration rewrites.
type Change struct {
	Path    string   `json:"path"`
	Content string   `json:"content"`
	What    []string `json:"what"`
}

// Options: the app's framework, and the domain and key for Clearlook.init when the app has none.
type Options struct {
	Framework string // flutter | react-native | expo | android | ios
	Domain    string
	Key       string
}

// Result is the whole migration.
type Result struct {
	Framework string   `json:"framework"`
	From      []string `json:"from"` // what the app used
	Changes   []Change `json:"changes"`
	Uses      []Use    `json:"uses"`    // every call found, rewritten or not
	ByHand    []Use    `json:"by_hand"` // the ones left to change by hand
	Auth      []Use    `json:"auth"`    // Firebase Auth code that leans on Dynamic Links (From firebase_auth)
	Notes     []string `json:"notes,omitempty"`
}

// Done is true when nothing is left by hand.
func (r Result) Done() bool {
	for _, u := range r.Auth {
		if !u.Auto && !u.Check {
			return false
		}
	}
	return len(r.ByHand) == 0
}

/* ── reading the app ── */

var skipDirs = map[string]bool{".git": true, "node_modules": true, "build": true, ".dart_tool": true, "Pods": true, ".gradle": true, ".idea": true,
	"DerivedData": true, ".expo": true, "dist": true, ".next": true, "vendor": true, ".symlinks": true, "ephemeral": true, ".build": true, "coverage": true}

var codeExt = map[string]bool{".dart": true, ".js": true, ".jsx": true, ".ts": true, ".tsx": true, ".kt": true, ".java": true, ".swift": true, ".m": true, ".mm": true}

// wanted: the files the migration reads
func wanted(rel string) bool {
	base := filepath.Base(rel)
	switch base {
	case "pubspec.yaml", "package.json", "Podfile", "AndroidManifest.xml", "Info.plist", "build.gradle", "build.gradle.kts",
		"Podfile.lock", "Package.resolved", "libs.versions.toml", "pubspec.lock", "firebase.json", "app.json":
		return true
	}
	return codeExt[filepath.Ext(rel)] || authConfigExt[filepath.Ext(rel)]
}

// Read gives the files of the app in dir the migration looks at (code, pubspec.yaml, package.json,
// Podfile, manifests, lock files and config the Firebase Auth scan reads). Up to 5,000 files of up
// to 1 MB each.
func Read(dir string) ([]File, error) {
	var out []File
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != dir && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if !wanted(rel) || len(out) >= 5000 {
			return nil
		}
		if st, err := d.Info(); err != nil || st.Size() > 1<<20 {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		out = append(out, File{Path: rel, Content: string(b)})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, err
}

// Write puts the changes into dir.
func Write(dir string, changes []Change) error {
	for _, c := range changes {
		p := filepath.Join(dir, filepath.FromSlash(c.Path))
		mode := os.FileMode(0o644)
		if st, err := os.Stat(p); err == nil {
			mode = st.Mode().Perm()
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(c.Content), mode); err != nil {
			return err
		}
	}
	return nil
}

/* ── what each old call is, and what to write instead ── */

type rule struct {
	from string
	ext  map[string]bool
	re   *regexp.Regexp
	auto bool
	fix  string
}

var (
	dart   = map[string]bool{".dart": true}
	js     = map[string]bool{".js": true, ".jsx": true, ".ts": true, ".tsx": true}
	kotlin = map[string]bool{".kt": true, ".java": true}
	swift  = map[string]bool{".swift": true, ".m": true, ".mm": true}
)

// rules are checked in order; the first that matches a line names it
var rules = []rule{
	// Flutter, Firebase
	{Firebase, dart, regexp.MustCompile(`import\s+['"]package:firebase_dynamic_links/`), true, "import 'package:clearlook/firebase.dart';"},
	{Firebase, dart, regexp.MustCompile(`\.getDynamicLink\s*\(`), false,
		"Not needed: Clearlook links reach onLink already resolved. Remove the call and read link.path in onLink."},
	{Firebase, dart, regexp.MustCompile(`\.(android|ios)\??\.(minimumVersion|clickTimestamp|matchType)\b`), false,
		"Clearlook sends older app versions to the store itself (the link's min version), so the app needn't check. Remove it."},
	{Firebase, dart, regexp.MustCompile(`\blongDynamicLink\s*:`), false,
		"Pass the parameters (link, androidParameters, iosParameters, …) instead of a long link: Clearlook builds the link from them."},
	{Firebase, dart, pageLink, true, ""},
	{Firebase, dart, regexp.MustCompile(`\b(FirebaseDynamicLinks|PendingDynamicLinkData|DynamicLinkParameters|AndroidParameters|IOSParameters|SocialMetaTagParameters|GoogleAnalyticsParameters|ITunesConnectAnalyticsParameters|NavigationInfoParameters|ShortDynamicLink|ShortDynamicLinkType)\b|\.(buildShortLink|buildLink)\s*\(`), true, ""},
	// Flutter, Branch
	{Branch, dart, regexp.MustCompile(`import\s+['"]package:flutter_branch_sdk/flutter_branch_sdk\.dart['"]\s*(as|show|hide)\b`), false,
		"Import package:clearlook/clearlook.dart instead, and use ClearlookLinks.instance (no prefix)."},
	{Branch, dart, regexp.MustCompile(`import\s+['"]package:flutter_branch_sdk/`), true, "import 'package:clearlook/clearlook.dart';"},
	{Branch, dart, regexp.MustCompile(`FlutterBranchSdk\.(listSession|getLatestReferringParams|setIdentity|init|initSession|validateSDKIntegration)\s*\(`), true, ""},
	{Branch, dart, regexp.MustCompile(`FlutterBranchSdk\.(getShortUrl|showShareSheet|shareWithLPLinkMetadata)\s*\(|\bBranchUniversalObject\b|\bBranchLinkProperties\b|\bBranchContentMetaData\b`), false,
		"await ClearlookLinks.instance.createLink(domain: …, link: 'https://yourapp.com/<the canonicalIdentifier page>', title: buo.title, description: buo.contentDescription, image: buo.imageUrl, utm: {'source': lp.channel, 'medium': lp.feature, 'campaign': lp.campaign}). Custom metadata goes on the link as query parameters; branchParams gives them back."},
	{Branch, dart, regexp.MustCompile(`FlutterBranchSdk\.(logout)\s*\(`), false, "Clearlook.setUserId has no logout: remove it (the next setUserId replaces the user)."},
	{Branch, dart, regexp.MustCompile(`\bBranchEvent\b|FlutterBranchSdk\.(trackContent|trackContentWithoutBuo)\s*\(`), false,
		"Clearlook.track('<event>', {…}): events are Clearlook analytics events. Purchases: Clearlook.track('purchase', {'value': …, 'currency': …})."},
	{Branch, dart, regexp.MustCompile(`FlutterBranchSdk\.\w+`), false, "No Clearlook counterpart: remove it, or tell us what you used it for."},
	// Flutter, AppsFlyer
	{OneLink, dart, regexp.MustCompile(`\bonDeepLinking\s*\(|\bAppsflyerSdk\b|package:appsflyer_sdk/`), false,
		"Links: ClearlookLinks.instance.onLink.listen((link) => …) and getInitialLink(); deep_link_value and deep_link_sub1-10 are query parameters of link.url (link.link.queryParameters['deep_link_value']). Keep AppsFlyer only if you still use it for ad attribution."},
	// React Native, Firebase
	{Firebase, js, regexp.MustCompile(`@react-native-firebase/dynamic-links`), true, ""},
	{Firebase, js, pageLink, true, ""},
	{Firebase, js, regexp.MustCompile(`\.resolveLink\s*\(`), false, "Not needed: Clearlook links reach onLink already resolved. Remove it."},
	{Firebase, js, regexp.MustCompile(`\.utmParameters\b`), false, "link.utm, keyed without utm_: link.utm.source, link.utm.medium, link.utm.campaign."},
	{Firebase, js, regexp.MustCompile(`\.minimumAppVersion\b`), false, "Clearlook sends older app versions to the store itself. Remove it."},
	{Firebase, js, regexp.MustCompile(`firebase\.dynamicLinks\s*\(`), false, "ClearlookLinks.getInitialLink() and ClearlookLinks.onLink(fn), from '@clearlookhq/react-native'."},
	// React Native, Branch
	{Branch, js, regexp.MustCompile(`['"]react-native-branch['"]`), true, ""},
	{Branch, js, regexp.MustCompile(`\bcreateBranchUniversalObject\s*\(|\.generateShortUrl\s*\(|\.showShareSheet\s*\(`), false,
		"await ClearlookLinks.createLink({ domain, link: 'https://yourapp.com/<the canonicalIdentifier page>', title, description, image, utm: { source: channel, medium: feature, campaign } }). Custom data goes on link as query parameters; branchParams gives them back."},
	{Branch, js, regexp.MustCompile(`\bBranchEvent\b|\.logEvent\s*\(`), false,
		"Clearlook.track('<event>', { … }): events are Clearlook analytics events. Purchases: Clearlook.track('purchase', { value, currency })."},
	{Branch, js, regexp.MustCompile(`\bbranch\.(logout|openURL|disableTracking|setRequestMetadata|lastAttributedTouchData)\s*\(`), false,
		"No Clearlook counterpart: remove it (Clearlook.setUserId replaces the user; links open through onLink)."},
	// React Native, AppsFlyer
	{OneLink, js, regexp.MustCompile(`['"]react-native-appsflyer['"]|\bappsFlyer\.onDeepLink\s*\(|\bonDeepLink\s*\(`), false,
		"ClearlookLinks.onLink((link) => …) and ClearlookLinks.getInitialLink(); deep_link_value is a query parameter of link.url. Keep AppsFlyer only if you still use it for ad attribution."},
	// Android
	{Firebase, kotlin, regexp.MustCompile(`com\.google\.firebase\.dynamiclinks|FirebaseDynamicLinks|Firebase\.dynamicLinks|\bdynamicLinks\b|PendingDynamicLinkData`), false,
		"ClearlookLinks.getInitialLink { link -> link?.let { open(it.path) } } and ClearlookLinks.onLink { link -> open(link.path) }; PendingDynamicLinkData.link → link.url or link.path; dynamicLink { } and shortLinkAsync { } → ClearlookLinks.createLink(LinkParams(domain, link, androidPackage = …)) { url -> }."},
	{Branch, kotlin, regexp.MustCompile(`io\.branch\.|\bBranch\.(getInstance|sessionBuilder|getAutoInstance|enableLogging)\b|BranchUniversalObject|LinkProperties`), false,
		"Clearlook.init(this, key, ClearlookOptions(linkDomains = listOf(\"<domain>\"))) in Application.onCreate, then ClearlookLinks.getInitialLink { } and ClearlookLinks.onLink { } in place of sessionBuilder(…).withCallback { }; ClearlookLinks.handleIntent(intent) in onNewIntent. Branch's link data are query parameters of link.url."},
	{OneLink, kotlin, regexp.MustCompile(`com\.appsflyer\.|AppsFlyerLib|DeepLinkListener|subscribeForDeepLink`), false,
		"ClearlookLinks.getInitialLink { } and ClearlookLinks.onLink { }; deep_link_value is a query parameter of link.url. Keep AppsFlyer only for ad attribution."},
	// iOS
	{Firebase, swift, regexp.MustCompile(`import\s+FirebaseDynamicLinks|DynamicLinks\.dynamicLinks\(\)|DynamicLinkComponents|\bDynamicLink\b|FIRDynamicLinks`), false,
		"ClearlookLinks.shared.handle(url) in .onOpenURL and in onContinueUserActivity (or application(_:continue:restorationHandler:)), then ClearlookLinks.shared.onLink { link in … }; DynamicLinkComponents + shorten → ClearlookLinks.shared.createLink(LinkParams(domain:link:…)). Remove FirebaseDynamicLinksCustomDomains from Info.plist."},
	{Branch, swift, regexp.MustCompile(`import\s+(BranchSDK|Branch)\b|Branch\.getInstance\(\)|BranchUniversalObject|BranchLinkProperties|\bBranchScene\b`), false,
		"Clearlook.start(key:options: .init(linkDomains: [\"<domain>\"])) at launch, ClearlookLinks.shared.handle(url) where Branch.getInstance().continue/application(open:) ran, and ClearlookLinks.shared.onLink { link in … } in place of initSession's callback. Branch's link data are query parameters of link.url."},
	{OneLink, swift, regexp.MustCompile(`import\s+AppsFlyerLib|AppsFlyerLib\.shared\(\)|DeepLinkDelegate|didResolveDeepLink`), false,
		"ClearlookLinks.shared.onLink { link in … }; deep_link_value is a query parameter of link.url. Keep AppsFlyer only for ad attribution."},
}

// find lists every old call in f, one per line
func find(f File) []Use {
	ext := filepath.Ext(f.Path)
	var out []Use
	for i, line := range strings.Split(f.Content, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "/*") {
			continue
		}
		for _, r := range rules {
			if r.ext[ext] && r.re.MatchString(line) {
				out = append(out, Use{File: f.Path, Line: i + 1, From: r.from, Code: clip(t, 160), Auto: r.auto, Fix: r.fix})
				break
			}
		}
	}
	return out
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

/* ── the rewrite ── */

var (
	fdlDartImport    = regexp.MustCompile(`(['"])package:firebase_dynamic_links/[^'"]+(['"])`)
	pageLink         = regexp.MustCompile(`https://[a-z0-9-]+\.page\.link\b`)
	branchDartImport = regexp.MustCompile(`(?m)^[ \t]*import\s+['"]package:flutter_branch_sdk/[^'"]+['"]\s*;[ \t]*\n?`)
	clearlookDartImp = regexp.MustCompile(`import\s+['"]package:clearlook/clearlook\.dart['"]`)
	dartImportLine   = regexp.MustCompile(`(?m)^import\s+[^\n]*;[ \t]*$`)
	branchInitDart   = regexp.MustCompile(`(?m)^[ \t]*(?:await\s+)?FlutterBranchSdk\.(?:init|validateSDKIntegration)\s*\((?:[^;(){}]|\([^;(){}]*\))*\)\s*;[ \t]*\n?`)
	branchIdDart     = regexp.MustCompile(`FlutterBranchSdk\.setIdentity\s*\(`)

	rnFDLImport    = regexp.MustCompile(`(?m)^[ \t]*import\s+(\w+)\s*(?:,\s*\{([^}]*)\})?\s*from\s*['"]@react-native-firebase/dynamic-links['"]\s*(;?)[ \t]*\n?`)
	rnBranchImport = regexp.MustCompile(`(?m)^[ \t]*import\s+(\w+)\s*(?:,\s*\{([^}]*)\})?\s*from\s*['"]react-native-branch['"]\s*(;?)[ \t]*\n?`)
	rnClearlookImp = regexp.MustCompile(`import\s*\{([^}]*)\}\s*from\s*['"]@clearlookhq/react-native['"]`)
	jsImportLine   = regexp.MustCompile(`(?m)^import\s[^\n]*$`)
)

// dartFile rewrites one Dart file whose every old call has a Clearlook twin
func dartFile(src, domain string) (string, []string) {
	var what []string
	s := src
	if fdlDartImport.MatchString(s) {
		s = fdlDartImport.ReplaceAllString(s, "${1}package:clearlook/firebase.dart$2")
		what = append(what, "firebase_dynamic_links → package:clearlook/firebase.dart (Firebase's names on Clearlook)")
	}
	if domain != "" && pageLink.MatchString(s) {
		s = pageLink.ReplaceAllString(s, "https://"+domain)
		what = append(what, "page.link → "+domain)
	}
	if branchDartImport.MatchString(s) || strings.Contains(s, "FlutterBranchSdk.") {
		s = branchDartImport.ReplaceAllString(s, "")
		s = branchInitDart.ReplaceAllString(s, "")
		s = strings.ReplaceAll(s, "FlutterBranchSdk.listSession(", "ClearlookLinks.instance.branchSession(")
		s = strings.ReplaceAll(s, "FlutterBranchSdk.initSession(", "ClearlookLinks.instance.branchSession(") // the old API's stream
		s = strings.ReplaceAll(s, "FlutterBranchSdk.getLatestReferringParams(", "ClearlookLinks.instance.getLatestReferringParams(")
		s = branchIdDart.ReplaceAllString(s, "Clearlook.setUserId(")
		what = append(what, "flutter_branch_sdk → ClearlookLinks (Branch-shaped session data)")
	}
	if strings.Contains(s, "ClearlookLinks.") && !clearlookDartImp.MatchString(s) && !strings.Contains(s, "package:clearlook/firebase.dart") {
		s = addImport(s, dartImportLine, "import 'package:clearlook/clearlook.dart';")
	}
	return s, what
}

// rnFile rewrites one JavaScript or TypeScript file whose every old call has a Clearlook twin
func rnFile(src, domain string) (string, []string, []string) {
	var what, old []string
	s := src
	if domain != "" && pageLink.MatchString(s) {
		s = pageLink.ReplaceAllString(s, "https://"+domain)
		what = append(what, "page.link → "+domain)
	}
	need := map[string]bool{}
	semi := ""
	if m := rnFDLImport.FindStringSubmatch(s); m != nil {
		name, named := m[1], m[2]
		semi = m[3]
		old = append(old, name)
		s = rnFDLImport.ReplaceAllString(s, "")
		s = regexp.MustCompile(`\b`+regexp.QuoteMeta(name)+`\s*\(\s*\)\s*\.\s*(getInitialLink|onLink|buildShortLink|buildLink)\b`).ReplaceAllString(s, "ClearlookLinks.$1")
		need["ClearlookLinks"] = true
		if strings.Contains(named, "FirebaseDynamicLinksTypes") || strings.Contains(s, "FirebaseDynamicLinksTypes") {
			s = regexp.MustCompile(`FirebaseDynamicLinksTypes\.DynamicLink(Type)?\b`).ReplaceAllString(s, "ClearlookLink")
			need["type ClearlookLink"] = true
		}
		what = append(what, "@react-native-firebase/dynamic-links → ClearlookLinks")
	}
	if m := rnBranchImport.FindStringSubmatch(s); m != nil {
		name := m[1]
		semi = m[3]
		old = append(old, name)
		q := regexp.QuoteMeta(name)
		if m[2] != "" || regexp.MustCompile(`\b`+q+`\.subscribe\s*\(\s*\{`).MatchString(s) {
			return src, nil, []string{name} // BranchEvent and friends, or subscribe({ onOpenStart, onOpenComplete }): by hand
		}
		s = rnBranchImport.ReplaceAllString(s, "")
		s = regexp.MustCompile(`\b`+q+`\.subscribe\s*\(`).ReplaceAllString(s, "ClearlookLinks.branchSubscribe(")
		s = regexp.MustCompile(`\b`+q+`\.getLatestReferringParams\s*\(`).ReplaceAllString(s, "ClearlookLinks.getLatestReferringParams(")
		need["ClearlookLinks"] = true
		if regexp.MustCompile(`\b` + q + `\.setIdentity\s*\(`).MatchString(s) {
			s = regexp.MustCompile(`\b`+q+`\.setIdentity\s*\(`).ReplaceAllString(s, "Clearlook.setUserId(")
			need["Clearlook"] = true
		}
		what = append(what, "react-native-branch → ClearlookLinks.branchSubscribe (Branch-shaped params)")
	}
	if len(need) == 0 {
		return s, what, old
	}
	return addRNNames(s, need, semi), what, old
}

// leftover: the rewrite left something of the old SDK behind (a call through a variable, a part
// file that can't import), so the file is changed by hand instead
func leftover(ext, src, next string, old []string) string {
	if pageLink.MatchString(next) {
		return "Change https://….page.link to the app's Clearlook domain (run platform links init, or pass --domain): Google turns page.link off."
	}
	if dart[ext] {
		if strings.Contains(src, "part of ") && strings.Contains(next, "ClearlookLinks.") && next != src {
			return "This is a part file, which can't import Clearlook: change it with its library file."
		}
		for _, w := range []string{"FlutterBranchSdk", "package:flutter_branch_sdk"} {
			if strings.Contains(next, w) {
				return "Rewrite this file by hand: it uses " + w + " in a way with no one-to-one Clearlook call."
			}
		}
	}
	if js[ext] {
		body := jsImportLine.ReplaceAllString(next, "")
		for _, n := range old {
			if regexp.MustCompile(`\b` + regexp.QuoteMeta(n) + `\b`).MatchString(body) {
				return "Rewrite this file by hand: " + n + " is used in a way with no one-to-one Clearlook call (through a variable, or subscribe({ … }))."
			}
		}
	}
	return ""
}

// addRNNames imports the names from @clearlookhq/react-native, into an import that is there already
func addRNNames(s string, need map[string]bool, semi string) string {
	if m := rnClearlookImp.FindStringSubmatchIndex(s); m != nil {
		have := s[m[2]:m[3]]
		names := strings.Split(have, ",")
		for i := range names {
			names[i] = strings.TrimSpace(names[i])
		}
		for n := range need {
			bare := strings.TrimPrefix(n, "type ")
			found := false
			for _, h := range names {
				if strings.TrimPrefix(h, "type ") == bare {
					found = true
				}
			}
			if !found {
				names = append(names, n)
			}
		}
		var keep []string
		for _, n := range names {
			if n != "" {
				keep = append(keep, n)
			}
		}
		return s[:m[2]] + " " + strings.Join(keep, ", ") + " " + s[m[3]:]
	}
	var names []string
	for n := range need {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		return strings.TrimPrefix(names[i], "type ") < strings.TrimPrefix(names[j], "type ")
	})
	return addImport(s, jsImportLine, "import { "+strings.Join(names, ", ")+" } from '@clearlookhq/react-native'"+semi)
}

// addImport puts line after the file's last import, or at the top
func addImport(s string, importRe *regexp.Regexp, line string) string {
	locs := importRe.FindAllStringIndex(s, -1)
	if len(locs) == 0 {
		return line + "\n" + s
	}
	end := locs[len(locs)-1][1]
	return s[:end] + "\n" + line + s[end:]
}

/* ── Clearlook.init, when the app has none ── */

var (
	dartMainAsync = regexp.MustCompile(`(?:Future<void>|void)\s+main\s*\([^)]*\)\s*async\s*\{`)
	ensureInit    = regexp.MustCompile(`WidgetsFlutterBinding\.ensureInitialized\(\)\s*;`)
)

func dartInit(src, domain, key string) (string, bool) {
	call := "await Clearlook.init('" + key + "', const ClearlookOptions(linkDomains: ['" + domain + "']));"
	if loc := ensureInit.FindStringIndex(src); loc != nil && dartMainAsync.MatchString(src) {
		indent := lineIndent(src, loc[0])
		s := src[:loc[1]] + "\n" + indent + call + src[loc[1]:]
		if !clearlookDartImp.MatchString(s) {
			s = addImport(s, dartImportLine, "import 'package:clearlook/clearlook.dart';")
		}
		return s, true
	}
	if loc := dartMainAsync.FindStringIndex(src); loc != nil {
		s := src[:loc[1]] + "\n  WidgetsFlutterBinding.ensureInitialized();\n  " + call + src[loc[1]:]
		if !clearlookDartImp.MatchString(s) {
			s = addImport(s, dartImportLine, "import 'package:clearlook/clearlook.dart';")
		}
		return s, true
	}
	return src, false
}

func lineIndent(s string, at int) string {
	start := strings.LastIndex(s[:at], "\n") + 1
	i := start
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return s[start:i]
}

func rnInit(src, domain, key string) string {
	semi := ""
	if strings.Contains(src, "';\n") || strings.Contains(src, "\";\n") {
		semi = ";"
	}
	s := addRNNames(src, map[string]bool{"Clearlook": true}, semi)
	locs := jsImportLine.FindAllStringIndex(s, -1)
	call := "Clearlook.init('" + key + "', { linkDomains: ['" + domain + "'] })" + semi
	if len(locs) == 0 {
		return call + "\n" + s
	}
	end := locs[len(locs)-1][1]
	return s[:end] + "\n\n" + call + s[end:]
}

/* ── dependencies ── */

var pubDep = func(name string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^[ \t]+` + regexp.QuoteMeta(name) + `:[^\n]*\n(?:[ \t]{4,}[^\n]*\n)*`)
}

func pubspec(src string, drop []string, add bool) (string, []string) {
	s := src
	var what []string
	for _, d := range drop {
		if re := pubDep(d); re.MatchString(s) {
			s = re.ReplaceAllString(s, "")
			what = append(what, "removed "+d)
		}
	}
	if add && !regexp.MustCompile(`(?m)^[ \t]+clearlook:`).MatchString(s) {
		re := regexp.MustCompile(`(?m)^dependencies:[ \t]*\n`)
		if loc := re.FindStringIndex(s); loc != nil {
			indent := "  "
			if m := regexp.MustCompile(`^([ \t]+)\S`).FindStringSubmatch(s[loc[1]:]); m != nil {
				indent = m[1]
			}
			s = s[:loc[1]] + indent + "clearlook: " + DartVersion + "\n" + s[loc[1]:]
			what = append(what, "added clearlook "+DartVersion)
		}
	}
	return s, what
}

func packageJSON(src string, drop []string, add bool) (string, []string, bool) {
	s := src
	var what []string
	for _, d := range drop {
		re := regexp.MustCompile(`(?m)^[ \t]*"` + regexp.QuoteMeta(d) + `"\s*:\s*"[^"]*"\s*,?[ \t]*\n`)
		if re.MatchString(s) {
			s = re.ReplaceAllString(s, "")
			what = append(what, "removed "+d)
		}
	}
	s = regexp.MustCompile(`,(\s*\n[ \t]*\})`).ReplaceAllString(s, "$1") // a removed last entry leaves a comma
	if add && !strings.Contains(s, `"@clearlookhq/react-native"`) {
		re := regexp.MustCompile(`"dependencies"\s*:\s*\{[ \t]*\n`)
		if loc := re.FindStringIndex(s); loc != nil {
			indent := "    "
			if m := regexp.MustCompile(`^([ \t]+)"`).FindStringSubmatch(s[loc[1]:]); m != nil {
				indent = m[1]
			}
			s = s[:loc[1]] + indent + `"@clearlookhq/react-native": "` + RNVersion + `",` + "\n" + s[loc[1]:]
			what = append(what, "added @clearlookhq/react-native "+RNVersion)
		}
	}
	return s, what, json.Valid([]byte(s))
}

/* ── the plan ── */

// Plan works out the whole migration for files, changing nothing.
func Plan(files []File, o Options) Result {
	res := Result{Framework: o.Framework, Changes: []Change{}, Uses: []Use{}, ByHand: []Use{}}
	from := map[string]bool{}
	byPath := map[string]*File{}
	for i := range files {
		byPath[files[i].Path] = &files[i]
	}
	changed := map[string]*Change{}
	put := func(path, content string, what ...string) {
		if c, ok := changed[path]; ok {
			c.Content = content
			c.What = append(c.What, what...)
			return
		}
		changed[path] = &Change{Path: path, Content: content, What: what}
	}
	current := func(path string) string {
		if c, ok := changed[path]; ok {
			return c.Content
		}
		if f, ok := byPath[path]; ok {
			return f.Content
		}
		return ""
	}
	stillUses := map[string]bool{} // packages a file left as it is still imports
	hasInit, hasDomains := false, false
	for _, f := range files {
		ext := filepath.Ext(f.Path)
		if strings.Contains(f.Content, "Clearlook.init(") || strings.Contains(f.Content, "Clearlook.start(") {
			hasInit = true
			if strings.Contains(f.Content, "linkDomains") {
				hasDomains = true
			}
		}
		if !codeExt[ext] {
			continue
		}
		uses := find(f)
		if len(uses) == 0 {
			continue
		}
		auto := true
		for _, u := range uses {
			from[u.From] = true
			if !u.Auto {
				auto = false
			}
		}
		// a file with a call that has no twin stays as it is, so the app still builds
		if !auto {
			for i := range uses {
				uses[i].Auto = false
				if uses[i].Fix == "" {
					uses[i].Fix = "Change it with the rest of this file: see the lines below it."
				}
				res.ByHand = append(res.ByHand, uses[i])
			}
			res.Uses = append(res.Uses, uses...)
			for _, u := range uses {
				switch {
				case u.From == Firebase && dart[ext]:
					stillUses["firebase_dynamic_links"] = true
				case u.From == Branch && dart[ext]:
					stillUses["flutter_branch_sdk"] = true
				case u.From == Firebase && js[ext]:
					stillUses["@react-native-firebase/dynamic-links"] = true
				case u.From == Branch && js[ext]:
					stillUses["react-native-branch"] = true
				}
			}
			continue
		}
		var next string
		var what, old []string
		switch {
		case dart[ext]:
			next, what = dartFile(f.Content, o.Domain)
		case js[ext]:
			next, what, old = rnFile(f.Content, o.Domain)
		}
		why := leftover(ext, f.Content, next, old)
		if next != f.Content && why == "" {
			put(f.Path, next, what...)
			res.Uses = append(res.Uses, uses...)
			continue
		}
		if why == "" {
			why = "This form couldn't be rewritten: use ClearlookLinks.getInitialLink() and onLink (see the migration table in the guide for your framework)."
		}
		for i := range uses {
			uses[i].Auto = false
			if uses[i].Fix == "" {
				uses[i].Fix = why
			}
			switch {
			case uses[i].From == Firebase && dart[ext]:
				stillUses["firebase_dynamic_links"] = true
			case uses[i].From == Branch && dart[ext]:
				stillUses["flutter_branch_sdk"] = true
			case uses[i].From == Firebase && js[ext]:
				stillUses["@react-native-firebase/dynamic-links"] = true
			case uses[i].From == Branch && js[ext]:
				stillUses["react-native-branch"] = true
			}
		}
		res.Uses = append(res.Uses, uses...)
		res.ByHand = append(res.ByHand, uses...)
	}
	for k := range from {
		res.From = append(res.From, k)
	}
	sort.Strings(res.From)

	// Firebase Auth code that leans on Dynamic Links, on top of the rewrite above
	auth, rewrites := authScan(files, current)
	res.Auth = append([]Use{}, auth...)
	for _, p := range sortedKeys(rewrites) {
		put(p, rewrites[p], "dynamicLinkDomain → linkDomain (already a Firebase Hosting domain)")
	}
	finish := func() Result {
		for _, c := range changed {
			res.Changes = append(res.Changes, *c)
		}
		sort.Slice(res.Changes, func(i, j int) bool { return res.Changes[i].Path < res.Changes[j].Path })
		sort.SliceStable(res.ByHand, func(i, j int) bool {
			if res.ByHand[i].File != res.ByHand[j].File {
				return res.ByHand[i].File < res.ByHand[j].File
			}
			return res.ByHand[i].Line < res.ByHand[j].Line
		})
		sort.SliceStable(res.Auth, func(i, j int) bool {
			if res.Auth[i].File != res.Auth[j].File {
				return res.Auth[i].File < res.Auth[j].File
			}
			return res.Auth[i].Line < res.Auth[j].Line
		})
		return res
	}
	if len(res.Uses) == 0 {
		return finish()
	}

	// Clearlook.init, once, where the app starts
	if !hasInit {
		if o.Domain == "" || o.Key == "" {
			res.Notes = append(res.Notes, "Add Clearlook.init with the project's key and link domain where the app starts: run platform links init first, or pass --domain and --key.")
		} else {
			done := false
			for _, f := range files {
				if done {
					break
				}
				switch {
				case o.Framework == "flutter" && strings.HasSuffix(f.Path, ".dart") && dartMainAsync.MatchString(current(f.Path)):
					if s, ok := dartInit(current(f.Path), o.Domain, o.Key); ok {
						put(f.Path, s, "Clearlook.init with "+o.Domain)
						done = true
					}
				case (o.Framework == "react-native" || o.Framework == "expo") && (f.Path == "index.js" || f.Path == "index.ts" || f.Path == "index.tsx"):
					put(f.Path, rnInit(current(f.Path), o.Domain, o.Key), "Clearlook.init with "+o.Domain)
					done = true
				}
			}
			if !done {
				res.ByHand = append(res.ByHand, Use{From: "clearlook", Fix: "Start Clearlook where the app starts: " + initLine(o)})
			}
		}
	} else if !hasDomains && o.Domain != "" {
		res.ByHand = append(res.ByHand, Use{From: "clearlook", Fix: "Clearlook.init is there without link domains: add linkDomains: ['" + o.Domain + "'] to its options, or links won't reach onLink."})
	}

	// dependencies: the old ones go once nothing uses them, Clearlook's comes in
	if _, ok := byPath["pubspec.yaml"]; ok && (from[Firebase] || from[Branch]) {
		var drop []string
		for _, d := range []string{"firebase_dynamic_links", "flutter_branch_sdk"} {
			if !stillUses[d] {
				drop = append(drop, d)
			}
		}
		if s, what := pubspec(current("pubspec.yaml"), drop, true); s != current("pubspec.yaml") {
			put("pubspec.yaml", s, what...)
		}
	}
	if _, ok := byPath["package.json"]; ok && (from[Firebase] || from[Branch]) {
		var drop []string
		for _, d := range []string{"@react-native-firebase/dynamic-links", "react-native-branch"} {
			if !stillUses[d] {
				drop = append(drop, d)
			}
		}
		s, what, ok := packageJSON(current("package.json"), drop, true)
		if !ok {
			res.ByHand = append(res.ByHand, Use{File: "package.json", From: "clearlook", Fix: "Add \"@clearlookhq/react-native\": \"" + RNVersion + "\" to dependencies and remove " + strings.Join(drop, " and ") + "."})
		} else if s != current("package.json") {
			put("package.json", s, what...)
		}
	}
	// native settings that only the old SDK reads
	for _, f := range files {
		switch filepath.Base(f.Path) {
		case "AndroidManifest.xml":
			if strings.Contains(f.Content, "io.branch.sdk.BranchKey") {
				res.Notes = append(res.Notes, f.Path+": the io.branch.sdk.BranchKey meta-data and Branch's intent filters can go once no build uses Branch.")
			}
		case "Info.plist": // FirebaseDynamicLinksCustomDomains is listed under Firebase Auth, by line
			if strings.Contains(f.Content, "<key>branch_key</key>") {
				res.Notes = append(res.Notes, f.Path+": branch_key and branch_universal_link_domains can go once no build uses Branch.")
			}
		case "Podfile":
			if strings.Contains(f.Content, "Firebase/DynamicLinks") || strings.Contains(f.Content, "FirebaseDynamicLinks") {
				res.Notes = append(res.Notes, f.Path+": remove the FirebaseDynamicLinks pod once no code imports it.")
			}
		}
	}
	if len(res.Uses) > 0 {
		res.Notes = append(res.Notes, "Old app builds keep calling the old SDK until people update: keep the old service on until most have, and keep your links' short names (the import does).")
	}

	return finish()
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func initLine(o Options) string {
	switch o.Framework {
	case "flutter":
		return "await Clearlook.init('" + o.Key + "', const ClearlookOptions(linkDomains: ['" + o.Domain + "'])); after WidgetsFlutterBinding.ensureInitialized() in main."
	case "react-native", "expo":
		return "Clearlook.init('" + o.Key + "', { linkDomains: ['" + o.Domain + "'] }) in index.js, before AppRegistry."
	case "android":
		return "Clearlook.init(this, \"" + o.Key + "\", ClearlookOptions(linkDomains = listOf(\"" + o.Domain + "\"))) in Application.onCreate."
	case "ios":
		return "Clearlook.start(key: \"" + o.Key + "\", options: .init(linkDomains: [\"" + o.Domain + "\"])) at launch."
	}
	return fmt.Sprintf("Clearlook.init with key %s and link domain %s.", o.Key, o.Domain)
}

// Summary is the result in a few lines, for the terminal, an agent or a pull request.
func (r Result) Summary() string {
	var b strings.Builder
	if len(r.Uses) == 0 {
		b.WriteString("No Firebase Dynamic Links, Branch or AppsFlyer OneLink calls found.\n")
		if len(r.Auth) > 0 {
			if len(r.Changes) > 0 {
				b.WriteString("\nChanged:\n")
				for _, c := range r.Changes {
					fmt.Fprintf(&b, "  %s: %s\n", c.Path, strings.Join(c.What, "; "))
				}
			}
			b.WriteString("\n" + authSummary(r.Auth))
		}
		return strings.TrimRight(b.String(), "\n")
	}
	var names []string
	for _, f := range r.From {
		names = append(names, Names[f])
	}
	auto := 0
	for _, u := range r.Uses {
		if u.Auto {
			auto++
		}
	}
	fmt.Fprintf(&b, "From %s: %d calls found, %d rewritten, %d to change by hand.\n", strings.Join(names, " and "), len(r.Uses), auto, len(r.ByHand))
	if len(r.Changes) > 0 {
		b.WriteString("\nChanged:\n")
		for _, c := range r.Changes {
			fmt.Fprintf(&b, "  %s: %s\n", c.Path, strings.Join(c.What, "; "))
		}
	}
	if len(r.ByHand) > 0 {
		b.WriteString("\nBy hand:\n")
		for _, u := range r.ByHand {
			if u.File != "" {
				fmt.Fprintf(&b, "  %s:%d  %s\n    → %s\n", u.File, u.Line, u.Code, u.Fix)
			} else {
				fmt.Fprintf(&b, "  %s\n", u.Fix)
			}
		}
	}
	if len(r.Auth) > 0 {
		b.WriteString("\n" + authSummary(r.Auth))
	}
	if len(r.Notes) > 0 {
		b.WriteString("\nAlso:\n")
		for _, n := range r.Notes {
			fmt.Fprintf(&b, "  %s\n", n)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
