package linkmigrate

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

/* Firebase Auth code that leans on Dynamic Links. When Dynamic Links shuts down (11 January 2027),
 * email link sign-in, password reset and email verification links stop opening apps that still
 * point Firebase Auth at a Dynamic Links domain. The fix (Firebase FAQ) is linkDomain, set to a
 * Firebase Hosting domain, in place of dynamicLinkDomain, on an Auth SDK new enough to read it:
 * iOS Firebase Auth 11.8.0, Android Firebase Auth 23.2.0 (BoM 33.9.0); OAuth on Android needs Auth
 * 20.0.0 (BoM 26). firebase_auth 5.5.0 and @react-native-firebase/auth 21.11.0 add linkDomain
 * (their changelogs). Web apps are not affected. App builds already in people's hands lose these
 * flows at shutdown.
 *
 * These links stay with Firebase Auth: Clearlook never handles /__/auth/ and doesn't start to. The
 * scan lists each line with the exact change. It rewrites only dynamicLinkDomain → linkDomain when
 * the value is already a Hosting domain (*.firebaseapp.com, *.web.app) and the app's Auth SDK is
 * read as new enough to have linkDomain, so the app still builds. Every other domain must change,
 * which only the app's owner can choose. */

// FirebaseAuth is the From of a Firebase Auth finding.
const FirebaseAuth = "firebase_auth"

// Auth SDK versions that read linkDomain
const (
	minIOSAuth     = "11.8.0"
	minAndroidAuth = "23.2.0"
	minAndroidBoM  = "33.9.0"
	minOAuthAuth   = "20.0.0"
	minOAuthBoM    = "26.0.0"
	minDartAuth    = "5.5.0"
	minRNAuth      = "21.11.0"
)

const hostingExample = "yourapp.firebaseapp.com"

var (
	objc = map[string]bool{".m": true, ".mm": true}
	java = map[string]bool{".java": true}

	// files read only for this scan
	authConfigExt = map[string]bool{".yaml": true, ".yml": true, ".properties": true, ".xcconfig": true, ".py": true, ".entitlements": true}

	reDynDomain    = regexp.MustCompile(`\bdynamicLinkDomain['"]?\s*(:|=[^=])|\bsetDynamicLinkDomain\s*[(:]|\bdynamic_link_domain\b`)
	reHandleInApp  = regexp.MustCompile(`\bhandleCodeInApp\s*[:=]\s*(true|YES)\b|\bsetHandleCodeInApp\s*[(:]\s*(true|YES)\b|\bhandle_code_in_app\s*=\s*True\b`)
	reAnyLinkDom   = regexp.MustCompile(`[lL]inkDomain|link_domain`)
	reEmailSignIn  = regexp.MustCompile(`\b(isSignInWithEmailLink|signInWithEmailLink)\b|\bsignIn\s*\(\s*withEmail:[^)]*\blink:|\bsignInWithEmail:[^\]]*\blink:`)
	reMobileJS     = regexp.MustCompile(`\b(iOS|android)\s*:|@react-native-firebase/auth`)
	reEmailUse     = regexp.MustCompile(`sendSignInLinkToEmail|SignInWithEmailLink|signInWithEmailLink|handleCodeInApp|setHandleCodeInApp|handle_code_in_app|[dD]ynamicLinkDomain|dynamic_link_domain|ActionCodeSettings|actionCodeSettings`)
	reOAuthUse     = regexp.MustCompile(`\bOAuthProvider\b|startActivityForSignInWithProvider|signInWithProvider`)
	reQuoted       = regexp.MustCompile(`@?['"]([^'"\n]+)['"]`)
	rePlistFDL     = regexp.MustCompile(`<key>\s*FirebaseDynamicLinksCustomDomains\s*</key>`)
	reEntPageLink  = regexp.MustCompile(`applinks:([a-z0-9-]+\.page\.link)`)
	reIntentFilter = regexp.MustCompile(`(?s)<intent-filter\b.*?</intent-filter>`)
	reHostPageLink = regexp.MustCompile(`android:host\s*=\s*"([^"]*\.page\.link)"`)

	rePodAuth     = regexp.MustCompile(`(?m)^ {2}- FirebaseAuth \((\d[\d.]*)\)`)
	reSPMVersion  = regexp.MustCompile(`"version"\s*:\s*"(\d[\d.]*)"`)
	reGradleCoord = regexp.MustCompile(`com\.google\.firebase:(firebase-bom|firebase-auth(?:-ktx)?):(\d[\d.]*)`)
	reTomlVersion = regexp.MustCompile(`^\s*([\w.-]+)\s*=\s*"(\d[\d.]*)"`)
	reTomlLib     = regexp.MustCompile(`module\s*=\s*"com\.google\.firebase:(firebase-bom|firebase-auth(?:-ktx)?)"|group\s*=\s*"com\.google\.firebase"\s*,\s*name\s*=\s*"(firebase-bom|firebase-auth(?:-ktx)?)"`)
	reTomlRef     = regexp.MustCompile(`version\.ref\s*=\s*"([^"]+)"`)
	reTomlVer     = regexp.MustCompile(`version\s*=\s*"(\d[\d.]*)"`)
	rePubAuth     = regexp.MustCompile(`(?m)^[ \t]+firebase_auth:[ \t]*(\S[^\n#]*)?`)
	rePubLockAuth = regexp.MustCompile(`(?m)^  firebase_auth:\n(?:    [^\n]*\n)*?    version: "(\d[\d.]*)"`)
	rePkgRNAuth   = regexp.MustCompile(`"@react-native-firebase/auth"\s*:\s*"([^"]+)"`)
	reFirstVer    = regexp.MustCompile(`\d+(?:\.\d+)*`)
	reWebFirebase = regexp.MustCompile(`"firebase"\s*:`)
)

// rewrites of dynamicLinkDomain to linkDomain, one per language; the value is the last group
var (
	renDartJS = regexp.MustCompile(`\bdynamicLinkDomain(\s*[:=]\s*)(['"])([^'"\n]+)(['"])`)
	renSwift  = regexp.MustCompile(`\.dynamicLinkDomain(\s*=\s*)"([^"\n]+)"`)
	renObjC   = regexp.MustCompile(`(\.dynamicLinkDomain\s*=\s*|setDynamicLinkDomain:\s*)@"([^"\n]+)"`)
	renJava   = regexp.MustCompile(`\bsetDynamicLinkDomain\((\s*)"([^"\n]+)"`)
	renKtDSL  = regexp.MustCompile(`\bdynamicLinkDomain\s*=\s*"([^"\n]+)"`)
)

func hostingDomain(v string) bool {
	v = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://"), "/")
	return strings.HasSuffix(v, ".firebaseapp.com") || strings.HasSuffix(v, ".web.app")
}

// renameLinkDomain renames every dynamicLinkDomain whose value is a Hosting domain
func renameLinkDomain(ext, s string) string {
	switch {
	case dart[ext] || js[ext]:
		return renDartJS.ReplaceAllStringFunc(s, func(m string) string {
			g := renDartJS.FindStringSubmatch(m)
			if !hostingDomain(g[3]) {
				return m
			}
			return "linkDomain" + g[1] + g[2] + g[3] + g[4]
		})
	case objc[ext]:
		return renObjC.ReplaceAllStringFunc(s, func(m string) string {
			g := renObjC.FindStringSubmatch(m)
			if !hostingDomain(g[2]) {
				return m
			}
			return strings.Replace(strings.Replace(m, ".dynamicLinkDomain", ".linkDomain", 1), "setDynamicLinkDomain:", "setLinkDomain:", 1)
		})
	case swift[ext]:
		return renSwift.ReplaceAllStringFunc(s, func(m string) string {
			g := renSwift.FindStringSubmatch(m)
			if !hostingDomain(g[2]) {
				return m
			}
			return ".linkDomain" + g[1] + `"` + g[2] + `"`
		})
	case kotlin[ext]:
		s = renJava.ReplaceAllStringFunc(s, func(m string) string {
			g := renJava.FindStringSubmatch(m)
			if !hostingDomain(g[2]) {
				return m
			}
			return "setLinkDomain(" + g[1] + `"` + g[2] + `"`
		})
		if !java[ext] { // Kotlin's actionCodeSettings { } builder: the Java setter always exists
			s = renKtDSL.ReplaceAllStringFunc(s, func(m string) string {
				g := renKtDSL.FindStringSubmatch(m)
				if !hostingDomain(g[1]) {
					return m
				}
				return `setLinkDomain("` + g[1] + `")`
			})
		}
	}
	return s
}

/* ── versions ── */

func parseVer(s string) []int {
	m := reFirstVer.FindString(s)
	if m == "" {
		return nil
	}
	var out []int
	for _, p := range strings.Split(m, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

// older: have is readable and lower than min
func older(have, min string) bool {
	a, b := parseVer(have), parseVer(min)
	if a == nil {
		return false
	}
	for i := 0; i < len(b); i++ {
		x := 0
		if i < len(a) {
			x = a[i]
		}
		if x != b[i] {
			return x < b[i]
		}
	}
	return false
}

func lineAt(s string, at int) int { return strings.Count(s[:at], "\n") + 1 }

func lineText(s string, n int) string {
	ls := strings.Split(s, "\n")
	if n-1 < len(ls) {
		return clip(strings.TrimSpace(ls[n-1]), 160)
	}
	return ""
}

/* ── the scan ── */

// sdks: the Auth SDK versions the app was read to have; ok means new enough for linkDomain
type sdks struct {
	ios, android, dart, rn             bool // read, and new enough
	iosOld, androidOld, dartOld, rnOld bool // read, and too old
	flutter                            bool
}

func (k sdks) ok(ext string) bool {
	switch {
	case dart[ext]:
		return k.dart && !k.dartOld
	case js[ext]:
		return k.rn && !k.rnOld
	case swift[ext]:
		return k.ios && !k.iosOld
	case kotlin[ext]:
		return k.android && !k.androidOld
	}
	return false
}

// needs: the Auth SDK the language's linkDomain needs, in a sentence
func needs(ext string, k sdks) string {
	switch {
	case dart[ext]:
		return "Needs firebase_auth " + minDartAuth + " or newer."
	case js[ext]:
		return "Needs @react-native-firebase/auth " + minRNAuth + " or newer (or a Firebase JS SDK with linkDomain)."
	case swift[ext]:
		return "Needs Firebase Auth " + minIOSAuth + " or newer on iOS."
	case kotlin[ext]:
		return "Needs Firebase Auth " + minAndroidAuth + " or newer on Android (BoM " + minAndroidBoM + " or newer)."
	}
	return ""
}

// setLine: how linkDomain is written in the language
func setLine(ext, domain string) string {
	switch {
	case dart[ext] || js[ext]:
		return "linkDomain: '" + domain + "'"
	case objc[ext]:
		return `settings.linkDomain = @"` + domain + `"`
	case swift[ext]:
		return `settings.linkDomain = "` + domain + `"`
	case java[ext]:
		return `.setLinkDomain("` + domain + `")`
	case kotlin[ext]:
		return `setLinkDomain("` + domain + `")`
	}
	return "linkDomain set to " + domain
}

func dynDomainFix(ext, line string, k sdks) string {
	if !codeExt[ext] {
		return "This setting names a Dynamic Links domain for Firebase Auth, which stops working on 11 January 2027. Change it to your Firebase Hosting domain (" + hostingExample + ") and pass it to Firebase Auth as linkDomain, not dynamicLinkDomain."
	}
	val := ""
	if m := reQuoted.FindStringSubmatch(line[reDynDomain.FindStringIndex(line)[0]:]); m != nil {
		val = m[1]
	}
	switch {
	case val != "" && hostingDomain(val):
		return val + " is already a Hosting domain, so only the name changes: " + setLine(ext, val) + " in place of dynamicLinkDomain. " + needs(ext, k)
	case val != "" && pageLink.MatchString("https://"+strings.TrimPrefix(val, "https://")):
		return "Google turns " + val + " off on 11 January 2027. Replace dynamicLinkDomain with " + setLine(ext, hostingExample) + ", using your Firebase Hosting domain or a custom domain added under Firebase Hosting. " + needs(ext, k)
	case val != "":
		return "If " + val + " is a custom domain on Firebase Hosting, write " + setLine(ext, val) + " in place of dynamicLinkDomain. If it is a Dynamic Links domain, it stops working on 11 January 2027: use " + setLine(ext, hostingExample) + " with your Hosting domain. " + needs(ext, k)
	}
	return "This value is a Dynamic Links domain, which stops working on 11 January 2027. Replace dynamicLinkDomain with " + setLine(ext, hostingExample) + ", using your Firebase Hosting domain. " + needs(ext, k)
}

// authScan lists the app's Firebase Auth code that leans on Dynamic Links, and the rewritten files
func authScan(files []File, current func(string) string) ([]Use, map[string]string) {
	var out []Use
	rewrites := map[string]string{}

	// does the app send email action links, sign in with OAuth, run on phones?
	emailUse, oauthUse, mobileJS := false, false, false
	for _, f := range files {
		ext := filepath.Ext(f.Path)
		if codeExt[ext] && reEmailUse.MatchString(f.Content) {
			emailUse = true
		}
		if (kotlin[ext] || dart[ext]) && reOAuthUse.MatchString(f.Content) {
			oauthUse = true
		}
		if filepath.Base(f.Path) == "package.json" && (strings.Contains(f.Content, `"react-native"`) || strings.Contains(f.Content, `"expo"`)) {
			mobileJS = true
		}
	}

	// the Auth SDK versions, where readable
	var k sdks
	var deps []Use
	add := func(f File, at int, fix string) {
		n := lineAt(f.Content, at)
		deps = append(deps, Use{File: f.Path, Line: n, From: FirebaseAuth, Code: lineText(f.Content, n), Fix: fix})
	}
	hasPubAuth := false
	for _, f := range files {
		if filepath.Base(f.Path) == "pubspec.yaml" && rePubAuth.MatchString(f.Content) {
			hasPubAuth = true
			k.flutter = true
		}
	}
	lockDart := ""
	for _, f := range files {
		if filepath.Base(f.Path) == "pubspec.lock" {
			if m := rePubLockAuth.FindStringSubmatch(f.Content); m != nil {
				lockDart = m[1] // what pub resolved, which outranks pubspec.yaml's range
				k.dart, k.dartOld = !older(lockDart, minDartAuth), older(lockDart, minDartAuth)
			}
		}
	}
	for _, f := range files {
		base := filepath.Base(f.Path)
		switch {
		case base == "Podfile.lock":
			for _, m := range rePodAuth.FindAllStringSubmatchIndex(f.Content, -1) {
				v := f.Content[m[2]:m[3]]
				if older(v, minIOSAuth) {
					k.iosOld = true
					if !emailUse {
						continue
					}
					fix := "FirebaseAuth " + v + " is older than " + minIOSAuth + ", which Firebase Auth email links need once Dynamic Links shuts down. Raise the Firebase pods to " + minIOSAuth + " or newer, then run pod update FirebaseAuth."
					if hasPubAuth {
						fix = "FirebaseAuth " + v + " is older than " + minIOSAuth + ", which Firebase Auth email links need once Dynamic Links shuts down. It comes from firebase_auth: update firebase_auth, then run pod update in ios."
					}
					add(f, m[0], fix)
				} else {
					k.ios = true
				}
			}
		case base == "Package.resolved":
			if !strings.Contains(f.Content, "firebase-ios-sdk") || !json.Valid([]byte(f.Content)) {
				continue
			}
			i := strings.Index(f.Content, "firebase-ios-sdk")
			end := i + 800
			if end > len(f.Content) {
				end = len(f.Content)
			}
			if m := reSPMVersion.FindStringSubmatchIndex(f.Content[i:end]); m != nil {
				v := f.Content[i+m[2] : i+m[3]]
				if older(v, minIOSAuth) {
					k.iosOld = true
					if emailUse {
						add(f, i+m[0], "firebase-ios-sdk "+v+" is older than "+minIOSAuth+", which Firebase Auth email links need once Dynamic Links shuts down. In Xcode, set the Firebase package to "+minIOSAuth+" or newer and update it.")
					}
				} else {
					k.ios = true
				}
			}
		case base == "build.gradle" || base == "build.gradle.kts" || base == "libs.versions.toml":
			check := func(at int, lib, v string) {
				bom := lib == "firebase-bom"
				name := "firebase-auth " + v
				min, minO := minAndroidAuth, minOAuthAuth
				if bom {
					name, min, minO = "Firebase BoM "+v, minAndroidBoM, minOAuthBoM
				}
				switch {
				case emailUse && older(v, min):
					k.androidOld = true
					add(f, at, name+" is older than "+min+", which Firebase Auth email links need once Dynamic Links shuts down. Change it to "+min+" or newer.")
				case oauthUse && older(v, minO):
					k.androidOld = true
					add(f, at, name+" is older than "+minO+", which sign in with OAuth providers needs once Dynamic Links shuts down. Change it to "+min+" or newer.")
				case older(v, min):
					k.androidOld = true
				default:
					k.android = true
				}
			}
			for _, m := range reGradleCoord.FindAllStringSubmatchIndex(f.Content, -1) {
				check(m[0], f.Content[m[2]:m[3]], f.Content[m[4]:m[5]])
			}
			if base == "libs.versions.toml" {
				versions := map[string]int{} // name → offset of its line in [versions]
				off := 0
				for _, l := range strings.SplitAfter(f.Content, "\n") {
					if m := reTomlVersion.FindStringSubmatch(l); m != nil {
						versions[m[1]] = off
					}
					off += len(l)
				}
				off = 0
				for _, l := range strings.SplitAfter(f.Content, "\n") {
					if m := reTomlLib.FindStringSubmatch(l); m != nil {
						lib := m[1] + m[2]
						if r := reTomlRef.FindStringSubmatch(l); r != nil {
							if at, ok := versions[r[1]]; ok {
								v := reTomlVersion.FindStringSubmatch(strings.SplitN(f.Content[at:], "\n", 2)[0])
								check(at, lib, v[2])
							}
						} else if v := reTomlVer.FindStringSubmatch(l); v != nil {
							check(off, lib, v[1])
						}
					}
					off += len(l)
				}
			}
		case base == "pubspec.yaml":
			m := rePubAuth.FindStringSubmatchIndex(f.Content)
			if m == nil {
				continue
			}
			v := lockDart
			if v == "" && m[2] >= 0 {
				v = f.Content[m[2]:m[3]]
			}
			if parseVer(v) == nil {
				continue
			}
			if older(v, minDartAuth) {
				k.dartOld = true
				if emailUse {
					add(f, m[0], "firebase_auth "+strings.TrimSpace(v)+" has no ActionCodeSettings.linkDomain, which Firebase Auth email links need once Dynamic Links shuts down. Change it to ^"+minDartAuth+" or newer, then run flutter pub upgrade firebase_auth.")
				}
			} else {
				k.dart = true
			}
		case base == "package.json":
			m := rePkgRNAuth.FindStringSubmatchIndex(f.Content)
			if m == nil {
				continue
			}
			v := f.Content[m[2]:m[3]]
			if parseVer(v) == nil {
				continue
			}
			if older(v, minRNAuth) {
				k.rnOld = true
				if emailUse {
					add(f, m[0], "@react-native-firebase/auth "+v+" allows versions without linkDomain, which Firebase Auth email links need once Dynamic Links shuts down. Change it to ^"+minRNAuth+" or newer, with the other @react-native-firebase packages on the same version.")
				}
			} else {
				k.rn = true
			}
		}
	}
	// a web Firebase SDK beside React Native Firebase: which one reads the settings is unclear
	for _, f := range files {
		if filepath.Base(f.Path) == "package.json" && reWebFirebase.MatchString(f.Content) {
			k.rn = false
		}
	}

	// the code and the native settings
	for _, f := range files {
		ext := filepath.Ext(f.Path)
		base := filepath.Base(f.Path)
		lines := strings.Split(f.Content, "\n")
		code := codeExt[ext]
		var uses []Use
		if code || authConfigExt[ext] || base == "firebase.json" || base == "app.json" {
			for i, line := range lines {
				t := strings.TrimSpace(line)
				if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "/*") || (!code && strings.HasPrefix(t, "#")) {
					continue
				}
				u := Use{File: f.Path, Line: i + 1, From: FirebaseAuth, Code: clip(t, 160)}
				switch {
				case reDynDomain.MatchString(line):
					u.Fix = dynDomainFix(ext, line, k)
					if code && k.ok(ext) && renameLinkDomain(ext, line) != line {
						u.Auto = true
					}
				case code && reHandleInApp.MatchString(line):
					lo, hi := i-12, i+13
					if lo < 0 {
						lo = 0
					}
					if hi > len(lines) {
						hi = len(lines)
					}
					win := strings.Join(lines[lo:hi], "\n")
					if reAnyLinkDom.MatchString(win) {
						continue // set already, or listed on its own line
					}
					if js[ext] && !reMobileJS.MatchString(win) && !strings.Contains(f.Content, "@react-native-firebase/auth") {
						continue // web only: not affected
					}
					u.Fix = "On older Auth SDKs this link went through your project's Dynamic Links domain, which stops working on 11 January 2027. Add " + setLine(ext, hostingExample) + " next to handleCodeInApp, with your Firebase Hosting domain. " + needs(ext, k)
				case code && reEmailSignIn.MatchString(line):
					if js[ext] && !mobileJS && !strings.Contains(f.Content, "@react-native-firebase") {
						continue // web only: not affected
					}
					u.Check = true
					u.Fix = "Keep this call. Once linkDomain is set, the link opens on your Firebase Hosting domain: add applinks:" + hostingExample + " (your Hosting domain) to Associated Domains on iOS and an intent filter for it on Android. Clearlook's onLink never gets /__/auth/ links."
				default:
					continue
				}
				uses = append(uses, u)
			}
		}
		switch {
		case base == "Info.plist":
			if loc := rePlistFDL.FindStringIndex(f.Content); loc != nil {
				n := lineAt(f.Content, loc[0])
				uses = append(uses, Use{File: f.Path, Line: n, From: FirebaseAuth, Code: lineText(f.Content, n),
					Fix: "Firebase Auth email links stop coming through these domains on 11 January 2027. Add applinks:" + hostingExample + " (your Hosting domain) to Associated Domains, and remove FirebaseDynamicLinksCustomDomains once no Dynamic Links code is left."})
			}
		case ext == ".entitlements" && emailUse:
			for _, m := range reEntPageLink.FindAllStringSubmatchIndex(f.Content, -1) {
				n := lineAt(f.Content, m[0])
				uses = append(uses, Use{File: f.Path, Line: n, From: FirebaseAuth, Code: lineText(f.Content, n),
					Fix: "Add applinks:" + hostingExample + " (your Firebase Hosting domain) for Firebase Auth email links. Remove applinks:" + f.Content[m[2]:m[3]] + " once nothing uses it: Google turns it off on 11 January 2027."})
			}
		case base == "AndroidManifest.xml":
			for _, blk := range reIntentFilter.FindAllStringIndex(f.Content, -1) {
				body := f.Content[blk[0]:blk[1]]
				if !strings.Contains(body, "/__/auth") {
					continue
				}
				for _, m := range reHostPageLink.FindAllStringSubmatchIndex(body, -1) {
					n := lineAt(f.Content, blk[0]+m[0])
					uses = append(uses, Use{File: f.Path, Line: n, From: FirebaseAuth, Code: lineText(f.Content, n),
						Fix: "Google turns " + body[m[2]:m[3]] + " off on 11 January 2027. Change android:host to your Firebase Hosting domain (" + hostingExample + ") and keep the /__/auth/ path."})
				}
			}
		}
		if len(uses) == 0 {
			continue
		}
		auto := false
		for _, u := range uses {
			auto = auto || u.Auto
		}
		if auto {
			if next := renameLinkDomain(ext, current(f.Path)); next != current(f.Path) {
				rewrites[f.Path] = next
			} else {
				for i := range uses {
					uses[i].Auto = false
				}
			}
		}
		out = append(out, uses...)
	}
	out = append(out, deps...)
	return out, rewrites
}

// authSummary: the Firebase Auth findings, for the terminal and an agent
func authSummary(us []Use) string {
	if len(us) == 0 {
		return ""
	}
	var b strings.Builder
	auto, hand, check := 0, 0, 0
	for _, u := range us {
		switch {
		case u.Auto:
			auto++
		case u.Check:
			check++
		default:
			hand++
		}
	}
	fmt.Fprintf(&b, "Firebase Auth email links: %d lines found, %d rewritten, %d to change by hand, %d to check.\n", len(us), auto, hand, check)
	b.WriteString("  These links stay with Firebase Auth on your Firebase Hosting domain; Clearlook never handles /__/auth/. App builds already in people's hands lose email sign-in, password reset and email verification on 11 January 2027, so ship the change before then.\n")
	for _, u := range us {
		mark := ""
		switch {
		case u.Auto:
			mark = " (rewritten)"
		case u.Check:
			mark = " (check)"
		}
		fmt.Fprintf(&b, "  %s:%d%s  %s\n    → %s\n", u.File, u.Line, mark, u.Code, u.Fix)
	}
	return b.String()
}
