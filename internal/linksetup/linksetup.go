// Package linksetup sets an app up for Clearlook app links from its own files (Deep Links PRD A1,
// DL-35). It is plain code with no network: the CLI (`clearlook links init`) uses it to read the
// app's IDs and change its files; the MCP tool setup_deep_links uses Steps to tell a coding agent
// exactly what to change.
//
//	Detect   the framework (Flutter, React Native, Expo, Android, iOS) and the Android package,
//	         iOS bundle ID and Team ID, from pubspec.yaml, package.json, app.json, build.gradle
//	         and project.pbxproj
//	Apply    adds the intent filter to the launcher activity, applinks:<domain> to the iOS
//	         entitlements (making the file and wiring it into the Xcode project when there is
//	         none), Flutter's "leave links to Clearlook" switches and Expo's app.json keys; each
//	         change is skipped when it is already there, so running it twice changes nothing
//	Steps    every step in words with the exact text, for agents and for what Apply can't do
package linksetup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	Flutter     = "flutter"
	ReactNative = "react-native"
	Expo        = "expo"
	Android     = "android"
	IOS         = "ios"
)

// Names are what people call each framework.
var Names = map[string]string{Flutter: "Flutter", ReactNative: "React Native", Expo: "Expo", Android: "Android (Kotlin or Java)", IOS: "iOS (Swift)"}

// Project is what Detect found. Paths are relative to Dir, with forward slashes.
type Project struct {
	Dir            string `json:"-"`
	Framework      string `json:"framework"`
	Name           string `json:"name"`
	AndroidPackage string `json:"android_package,omitempty"`
	IOSBundleID    string `json:"ios_bundle_id,omitempty"`
	IOSTeamID      string `json:"ios_team_id,omitempty"`
	Manifest       string `json:"manifest,omitempty"`
	Entitlements   string `json:"entitlements,omitempty"` // the file the Xcode project names, or the one to make
	PBXProj        string `json:"pbxproj,omitempty"`
	InfoPlist      string `json:"info_plist,omitempty"` // Flutter's Runner/Info.plist
	AppJSON        string `json:"app_json,omitempty"`   // Expo
	Installer      string `json:"installer,omitempty"`  // npm | yarn | pnpm | bun
}

var (
	appIDRe     = regexp.MustCompile(`(?m)^\s*applicationId\s*(?:=\s*)?["']([A-Za-z0-9_.]+)["']`)
	namespaceRe = regexp.MustCompile(`(?m)^\s*namespace\s*(?:=\s*)?["']([A-Za-z0-9_.]+)["']`)
	bundleRe    = regexp.MustCompile(`PRODUCT_BUNDLE_IDENTIFIER = "?([^";]+)"?;`)
	teamRe      = regexp.MustCompile(`DEVELOPMENT_TEAM = "?([A-Z0-9]{10})"?;`)
	entRe       = regexp.MustCompile(`CODE_SIGN_ENTITLEMENTS = "?([^";]+)"?;`)
	pubNameRe   = regexp.MustCompile(`(?m)^name:\s*([A-Za-z0-9_]+)`)
)

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func read(p string) string { b, _ := os.ReadFile(p); return string(b) }

// Detect looks at dir and says what app it is.
func Detect(dir string) (Project, error) {
	p := Project{Dir: dir}
	pub := read(filepath.Join(dir, "pubspec.yaml"))
	pkg := map[string]any{}
	json.Unmarshal([]byte(read(filepath.Join(dir, "package.json"))), &pkg)
	deps := map[string]bool{}
	for _, k := range []string{"dependencies", "devDependencies"} {
		if m, ok := pkg[k].(map[string]any); ok {
			for d := range m {
				deps[d] = true
			}
		}
	}
	switch {
	case strings.Contains(pub, "flutter:"):
		p.Framework = Flutter
		if m := pubNameRe.FindStringSubmatch(pub); m != nil {
			p.Name = m[1]
		}
	case deps["expo"] && !exists(filepath.Join(dir, "android")) && !exists(filepath.Join(dir, "ios")):
		p.Framework = Expo
	case deps["react-native"]:
		p.Framework = ReactNative
	case exists(filepath.Join(dir, "app", "src", "main", "AndroidManifest.xml")):
		p.Framework = Android
	default:
		if x := xcodeproj(dir); x != "" {
			p.Framework = IOS
		}
	}
	if p.Framework == "" {
		return p, errors.New("This folder doesn't look like a Flutter, React Native, Expo, Android or iOS app. Run it in the app's own folder (the one with pubspec.yaml, package.json, app/build.gradle or the .xcodeproj).")
	}
	if p.Name == "" {
		if n, ok := pkg["name"].(string); ok {
			p.Name = n
		}
	}
	for _, f := range []string{"bun.lockb", "bun.lock", "pnpm-lock.yaml", "yarn.lock"} {
		if exists(filepath.Join(dir, f)) {
			p.Installer = map[string]string{"bun.lockb": "bun", "bun.lock": "bun", "pnpm-lock.yaml": "pnpm", "yarn.lock": "yarn"}[f]
			break
		}
	}
	if p.Installer == "" && p.Framework != Flutter {
		p.Installer = "npm"
	}

	if p.Framework == Expo {
		p.AppJSON = "app.json"
		var a struct {
			Expo struct {
				Name    string `json:"name"`
				Android struct {
					Package string `json:"package"`
				} `json:"android"`
				IOS struct {
					BundleIdentifier string `json:"bundleIdentifier"`
					AppleTeamID      string `json:"appleTeamId"`
				} `json:"ios"`
			} `json:"expo"`
		}
		if err := json.Unmarshal([]byte(read(filepath.Join(dir, "app.json"))), &a); err != nil && !exists(filepath.Join(dir, "app.json")) {
			return p, errors.New("This Expo app has no app.json (app.config.js can't be changed for you). Add the keys from the steps yourself, or add an app.json.")
		}
		p.AndroidPackage, p.IOSBundleID, p.IOSTeamID = a.Expo.Android.Package, a.Expo.IOS.BundleIdentifier, a.Expo.IOS.AppleTeamID
		if a.Expo.Name != "" {
			p.Name = a.Expo.Name
		}
		return p, nil
	}

	// Android
	android := "android"
	if p.Framework == Android {
		android = "."
	}
	if p.Framework != IOS {
		gradle := read(filepath.Join(dir, android, "app", "build.gradle"))
		if gradle == "" {
			gradle = read(filepath.Join(dir, android, "app", "build.gradle.kts"))
		}
		if m := appIDRe.FindStringSubmatch(gradle); m != nil {
			p.AndroidPackage = m[1]
		} else if m := namespaceRe.FindStringSubmatch(gradle); m != nil {
			p.AndroidPackage = m[1]
		}
		if m := filepath.ToSlash(filepath.Join(android, "app", "src", "main", "AndroidManifest.xml")); exists(filepath.Join(dir, m)) {
			p.Manifest = strings.TrimPrefix(m, "./")
		}
	}

	// iOS
	ios := "ios"
	if p.Framework == IOS {
		ios = "."
	}
	if p.Framework != Android {
		x := xcodeproj(filepath.Join(dir, ios))
		if x != "" {
			target := strings.TrimSuffix(x, ".xcodeproj")
			p.PBXProj = clean(filepath.Join(ios, x, "project.pbxproj"))
			pbx := read(filepath.Join(dir, p.PBXProj))
			p.IOSBundleID = appBundle(pbx)
			if m := teamRe.FindStringSubmatch(pbx); m != nil {
				p.IOSTeamID = m[1]
			}
			if m := entRe.FindStringSubmatch(pbx); m != nil {
				p.Entitlements = clean(filepath.Join(ios, m[1]))
			} else {
				p.Entitlements = clean(filepath.Join(ios, target, target+".entitlements"))
			}
			if p.Framework == Flutter {
				p.InfoPlist = clean(filepath.Join(ios, "Runner", "Info.plist"))
			}
			if p.Name == "" {
				p.Name = target
			}
		}
	}
	return p, nil
}

func clean(p string) string { return strings.TrimPrefix(filepath.ToSlash(filepath.Clean(p)), "./") }

func xcodeproj(dir string) string {
	es, _ := os.ReadDir(dir)
	var names []string
	for _, e := range es {
		if e.IsDir() && strings.HasSuffix(e.Name(), ".xcodeproj") && e.Name() != "Pods.xcodeproj" {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

// appBundle: the app's own bundle ID (not its tests or extensions, which add a part to it)
func appBundle(pbx string) string {
	var ids []string
	for _, m := range bundleRe.FindAllStringSubmatch(pbx, -1) {
		id := m[1]
		if strings.Contains(id, "$(") || strings.HasSuffix(strings.ToLower(id), "tests") {
			continue
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return len(ids[i]) < len(ids[j]) })
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

/* ── changing the files ── */

// Change is one file Apply wrote (or would write).
type Change struct {
	File string `json:"file"`
	What string `json:"what"`
	New  bool   `json:"new,omitempty"`
}

// Apply changes the app's files for domain. dry only says what it would change.
func Apply(p Project, domain string, dry bool) ([]Change, error) {
	var out []Change
	write := func(rel, what, body string, isNew bool) error {
		out = append(out, Change{File: rel, What: what, New: isNew})
		if dry {
			return nil
		}
		path := filepath.Join(p.Dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if st, err := os.Stat(path); err == nil {
			mode = st.Mode().Perm()
		}
		return os.WriteFile(path, []byte(body), mode)
	}
	if p.Framework == Expo {
		body, changed, err := expoJSON(read(filepath.Join(p.Dir, p.AppJSON)), domain)
		if err != nil {
			return nil, err
		}
		if changed {
			if err := write(p.AppJSON, "Associated Domains, the Android intent filter and the Clearlook plugin", body, false); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	if p.Manifest != "" && p.AndroidPackage != "" {
		m := read(filepath.Join(p.Dir, p.Manifest))
		if next, ok := manifest(m, domain, p.Framework == Flutter); ok && next != m {
			if err := write(p.Manifest, "the intent filter for https://"+domain+" on the launcher activity", next, false); err != nil {
				return nil, err
			}
		}
	}
	if p.PBXProj != "" && p.IOSBundleID != "" {
		ent := filepath.Join(p.Dir, p.Entitlements)
		if exists(ent) {
			e := read(ent)
			if next := entitlements(e, domain); next != e {
				if err := write(p.Entitlements, "applinks:"+domain, next, false); err != nil {
					return nil, err
				}
			}
		} else {
			pbx := read(filepath.Join(p.Dir, p.PBXProj))
			rel := strings.TrimPrefix(p.Entitlements, filepath.ToSlash(filepath.Dir(filepath.Dir(p.PBXProj)))+"/")
			if filepath.Dir(filepath.Dir(p.PBXProj)) == "." {
				rel = p.Entitlements
			}
			next, ok := wireEntitlements(pbx, p.IOSBundleID, rel)
			if !ok {
				return out, fmt.Errorf("Couldn't add the entitlements file to %s for you. In Xcode, pick the app target, then Signing & Capabilities › + Capability › Associated Domains, and add applinks:%s", p.PBXProj, domain)
			}
			if err := write(p.Entitlements, "a new entitlements file with applinks:"+domain, entitlements(emptyPlist, domain), true); err != nil {
				return nil, err
			}
			if err := write(p.PBXProj, "the app target now uses "+rel, next, false); err != nil {
				return nil, err
			}
		}
	}
	if p.InfoPlist != "" && exists(filepath.Join(p.Dir, p.InfoPlist)) {
		pl := read(filepath.Join(p.Dir, p.InfoPlist))
		if !strings.Contains(pl, "FlutterDeepLinkingEnabled") {
			if next, ok := beforeLastDict(pl, "\t<key>FlutterDeepLinkingEnabled</key>\n\t<false/>\n"); ok {
				if err := write(p.InfoPlist, "FlutterDeepLinkingEnabled off, so links reach Clearlook once", next, false); err != nil {
					return nil, err
				}
			}
		}
	}
	return out, nil
}

func intentFilter(indent, domain string) string {
	in := indent + "    "
	return indent + "<intent-filter android:autoVerify=\"true\">\n" +
		in + "<action android:name=\"android.intent.action.VIEW\" />\n" +
		in + "<category android:name=\"android.intent.category.DEFAULT\" />\n" +
		in + "<category android:name=\"android.intent.category.BROWSABLE\" />\n" +
		in + "<data android:scheme=\"https\" android:host=\"" + domain + "\" />\n" +
		indent + "</intent-filter>\n"
}

// manifest adds the intent filter after the launcher activity's MAIN filter (and Flutter's switch)
func manifest(m, domain string, flutter bool) (string, bool) {
	if strings.Contains(m, `android:host="`+domain+`"`) {
		if !flutter || strings.Contains(m, "flutter_deeplinking_enabled") {
			return m, true
		}
	}
	i := strings.Index(m, "android.intent.action.MAIN")
	if i < 0 {
		return m, false
	}
	end := strings.Index(m[i:], "</intent-filter>")
	if end < 0 {
		return m, false
	}
	at := i + end + len("</intent-filter>")
	if nl := strings.IndexByte(m[at:], '\n'); nl >= 0 {
		at += nl + 1
	}
	// the indentation of the MAIN filter's opening tag
	open := strings.LastIndex(m[:i], "<intent-filter")
	lineStart := strings.LastIndexByte(m[:open], '\n') + 1
	indent := m[lineStart:open]
	add := ""
	if !strings.Contains(m, `android:host="`+domain+`"`) {
		add += intentFilter(indent, domain)
	}
	if flutter && !strings.Contains(m, "flutter_deeplinking_enabled") {
		add += indent + "<meta-data android:name=\"flutter_deeplinking_enabled\" android:value=\"false\" />\n"
	}
	return m[:at] + add + m[at:], true
}

const emptyPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
</dict>
</plist>
`

func beforeLastDict(pl, add string) (string, bool) {
	i := strings.LastIndex(pl, "</dict>")
	if i < 0 {
		return pl, false
	}
	return pl[:i] + add + pl[i:], true
}

// entitlements adds applinks:<domain> to the associated domains, making the key when needed
func entitlements(e, domain string) string {
	want := "applinks:" + domain
	if strings.Contains(e, "<string>"+want+"</string>") {
		return e
	}
	k := strings.Index(e, "<key>com.apple.developer.associated-domains</key>")
	if k >= 0 {
		a := strings.Index(e[k:], "<array>")
		if a >= 0 {
			at := k + a + len("<array>")
			return e[:at] + "\n\t\t<string>" + want + "</string>" + e[at:]
		}
		if a := strings.Index(e[k:], "<array/>"); a >= 0 {
			at := k + a
			return e[:at] + "<array>\n\t\t<string>" + want + "</string>\n\t</array>" + e[at+len("<array/>"):]
		}
	}
	next, _ := beforeLastDict(e, "\t<key>com.apple.developer.associated-domains</key>\n\t<array>\n\t\t<string>"+want+"</string>\n\t</array>\n")
	return next
}

// wireEntitlements points each build configuration of the app target at the entitlements file
func wireEntitlements(pbx, bundle, rel string) (string, bool) {
	lines := strings.SplitAfter(pbx, "\n")
	var b strings.Builder
	n := 0
	for _, ln := range lines {
		if m := bundleRe.FindStringSubmatch(ln); m != nil && m[1] == bundle {
			indent := ln[:len(ln)-len(strings.TrimLeft(ln, " \t"))]
			b.WriteString(indent + "CODE_SIGN_ENTITLEMENTS = " + quote(rel) + ";\n")
			n++
		}
		b.WriteString(ln)
	}
	return b.String(), n > 0
}

func quote(s string) string {
	if regexp.MustCompile(`^[A-Za-z0-9_./]+$`).MatchString(s) {
		return s
	}
	return `"` + s + `"`
}

/* ── Expo's app.json, keeping its order ── */

type kv struct {
	k string
	v any
}
type object []kv

func (o object) get(k string) (any, int) {
	for i, x := range o {
		if x.k == k {
			return x.v, i
		}
	}
	return nil, -1
}

func (o *object) set(k string, v any) {
	if _, i := o.get(k); i >= 0 {
		(*o)[i].v = v
		return
	}
	*o = append(*o, kv{k, v})
}

func decode(d *json.Decoder) (any, error) {
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch t {
	case json.Delim('{'):
		var o object
		for d.More() {
			kt, err := d.Token()
			if err != nil {
				return nil, err
			}
			v, err := decode(d)
			if err != nil {
				return nil, err
			}
			o = append(o, kv{kt.(string), v})
		}
		d.Token()
		return o, nil
	case json.Delim('['):
		a := []any{}
		for d.More() {
			v, err := decode(d)
			if err != nil {
				return nil, err
			}
			a = append(a, v)
		}
		d.Token()
		return a, nil
	}
	return t, nil
}

func encode(b *bytes.Buffer, v any, indent string) {
	switch x := v.(type) {
	case object:
		if len(x) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		for i, e := range x {
			k, _ := json.Marshal(e.k)
			b.WriteString(indent + "  " + string(k) + ": ")
			encode(b, e.v, indent+"  ")
			if i < len(x)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString(indent + "}")
	case []any:
		if len(x) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		for i, e := range x {
			b.WriteString(indent + "  ")
			encode(b, e, indent+"  ")
			if i < len(x)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString(indent + "]")
	case json.Number:
		b.WriteString(x.String())
	default:
		j, _ := json.Marshal(x)
		b.WriteString(string(j))
	}
}

func objOf(v any) object { o, _ := v.(object); return o }

// expoJSON adds the domain to ios.associatedDomains and android.intentFilters, and the plugin
func expoJSON(src, domain string) (string, bool, error) {
	d := json.NewDecoder(strings.NewReader(src))
	d.UseNumber()
	root, err := decode(d)
	if err != nil {
		return "", false, errors.New("app.json isn't valid JSON, so it wasn't changed: " + err.Error())
	}
	top := objOf(root)
	expo := objOf(func() any { v, _ := top.get("expo"); return v }())
	changed := false

	ios := objOf(func() any { v, _ := expo.get("ios"); return v }())
	ad, _ := ios.get("associatedDomains")
	list, _ := ad.([]any)
	if !hasString(list, "applinks:"+domain) {
		ios.set("associatedDomains", append(list, "applinks:"+domain))
		expo.set("ios", ios)
		changed = true
	}

	android := objOf(func() any { v, _ := expo.get("android"); return v }())
	f, _ := android.get("intentFilters")
	filters, _ := f.([]any)
	if !strings.Contains(fmt.Sprint(filters), domain) {
		filters = append(filters, object{{"action", "VIEW"}, {"autoVerify", true}, {"category", []any{"BROWSABLE", "DEFAULT"}},
			{"data", []any{object{{"scheme", "https"}, {"host", domain}}}}})
		android.set("intentFilters", filters)
		expo.set("android", android)
		changed = true
	}

	pl, _ := expo.get("plugins")
	plugins, _ := pl.([]any)
	if !strings.Contains(fmt.Sprint(plugins), "@clearlookhq/react-native") {
		expo.set("plugins", append(plugins, "@clearlookhq/react-native"))
		changed = true
	}
	if !changed {
		return src, false, nil
	}
	top.set("expo", expo)
	var b bytes.Buffer
	encode(&b, top, "")
	b.WriteString("\n")
	return b.String(), true, nil
}

func hasString(xs []any, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

/* ── the steps, in words ── */

// Step is one thing to do, with the exact text.
type Step struct {
	Title string `json:"title"`
	File  string `json:"file,omitempty"` // the file to change
	Run   string `json:"run,omitempty"`  // a command to run in the app's folder
	Code  string `json:"code,omitempty"` // text to add
	Note  string `json:"note,omitempty"`
}

// InstallCommand adds the SDK to the app.
func InstallCommand(p Project) string {
	switch p.Framework {
	case Flutter:
		return "flutter pub add clearlook"
	case Expo:
		return "npx expo install @clearlookhq/react-native"
	case ReactNative:
		add := map[string]string{"npm": "npm install", "yarn": "yarn add", "pnpm": "pnpm add", "bun": "bun add"}[p.Installer]
		if add == "" {
			add = "npm install"
		}
		return add + " @clearlookhq/react-native && (cd ios && pod install)"
	}
	return ""
}

// Steps: everything to do for framework, in order. key is the project's public key.
func Steps(p Project, domain, key string) []Step {
	var s []Step
	if c := InstallCommand(p); c != "" {
		s = append(s, Step{Title: "Add the Clearlook SDK", Run: c})
	} else if p.Framework == Android {
		s = append(s, Step{Title: "Add the Clearlook SDK", File: "app/build.gradle.kts", Code: `implementation("dev.clearlook:android:0.0.1")`, Note: "Under dependencies."})
	} else if p.Framework == IOS {
		s = append(s, Step{Title: "Add the Clearlook SDK", Note: "In Xcode: File › Add Package Dependencies, then https://github.com/clearlookhq/clearlook-ios."})
	}
	if p.Framework == Expo {
		s = append(s, Step{Title: "Tell Android and iPhone about the domain", File: "app.json",
			Code: `"ios": { "associatedDomains": ["applinks:` + domain + `"] },
"android": { "intentFilters": [{ "action": "VIEW", "autoVerify": true, "category": ["BROWSABLE", "DEFAULT"], "data": [{ "scheme": "https", "host": "` + domain + `" }] }] },
"plugins": ["@clearlookhq/react-native"]`, Note: "Inside expo. Then a development build: npx expo run:android and npx expo run:ios (Expo Go can't load native code)."})
	} else {
		manifest := orStr(p.Manifest, map[bool]string{true: "app/src/main/AndroidManifest.xml", false: "android/app/src/main/AndroidManifest.xml"}[p.Framework == Android])
		if p.Framework != IOS {
			code := strings.TrimRight(intentFilter("", domain), "\n")
			if p.Framework == Flutter {
				code += "\n<meta-data android:name=\"flutter_deeplinking_enabled\" android:value=\"false\" />"
			}
			s = append(s, Step{Title: "Android: open links to " + domain + " in the app", File: manifest, Code: code, Note: "Inside the main <activity>, after its MAIN/LAUNCHER intent filter."})
		}
		if p.Framework != Android {
			s = append(s, Step{Title: "iPhone: the Associated Domain", File: orStr(p.Entitlements, "the app's .entitlements file"),
				Code: "<key>com.apple.developer.associated-domains</key>\n<array>\n\t<string>applinks:" + domain + "</string>\n</array>",
				Note: "Or in Xcode: the app target, Signing & Capabilities › + Capability › Associated Domains. A new entitlements file also needs CODE_SIGN_ENTITLEMENTS set on the app target."})
		}
		if p.Framework == Flutter {
			s = append(s, Step{Title: "iPhone: leave links to Clearlook", File: orStr(p.InfoPlist, "ios/Runner/Info.plist"), Code: "<key>FlutterDeepLinkingEnabled</key>\n<false/>"})
		}
	}
	s = append(s, Step{Title: "Start Clearlook and open the screen", Code: initCode(p.Framework, domain, key),
		Note: "Replace the navigation call with your router's. link.path is the page path, like /product/42."})
	return s
}

func orStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func initCode(fw, domain, key string) string {
	switch fw {
	case Flutter:
		return `import 'package:clearlook/clearlook.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await Clearlook.init('` + key + `', const ClearlookOptions(linkDomains: ['` + domain + `']));
  runApp(const MyApp());
  final first = await ClearlookLinks.instance.getInitialLink();
  if (first != null) router.go(first.path);
  ClearlookLinks.instance.onLink.listen((link) => router.go(link.path));
}`
	case ReactNative, Expo:
		return `import { Clearlook, ClearlookLinks } from '@clearlookhq/react-native'

Clearlook.init('` + key + `', { linkDomains: ['` + domain + `'] })
const first = await ClearlookLinks.getInitialLink()
if (first) navigation.navigate(first.path)
ClearlookLinks.onLink((link) => navigation.navigate(link.path))`
	case Android:
		return `Clearlook.init(this, "` + key + `", ClearlookOptions(linkDomains = listOf("` + domain + `")))

ClearlookLinks.getInitialLink { link -> link?.let { navigate(it.path) } }
val sub = ClearlookLinks.onLink { link -> navigate(link.path) }`
	case IOS:
		return `import Clearlook

Clearlook.start(key: "` + key + `", options: .init(linkDomains: ["` + domain + `"]))
ClearlookLinks.shared.getInitialLink { link in if let link { router.go(link.path) } }
let sub = ClearlookLinks.shared.onLink { link in router.go(link.path) }

// on the root view
.onOpenURL { url in ClearlookLinks.shared.handle(url) }
.onContinueUserActivity(NSUserActivityTypeBrowsingWeb) { a in
  if let url = a.webpageURL { ClearlookLinks.shared.handle(url) }
}`
	}
	return ""
}
