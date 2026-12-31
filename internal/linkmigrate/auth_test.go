package linkmigrate

import (
	"strconv"
	"strings"
	"testing"
)

// authOf runs the plan and gives the Firebase Auth findings by "file:line"
func authOf(t *testing.T, fw string, files ...File) (Result, map[string]Use) {
	t.Helper()
	r := Plan(files, Options{Framework: fw, Domain: "go.shop.example", Key: "k"})
	by := map[string]Use{}
	for _, u := range r.Auth {
		if u.From != FirebaseAuth {
			t.Errorf("from %q: %+v", u.From, u)
		}
		if u.Fix == "" || strings.ContainsAny(u.Fix, "—–") {
			t.Errorf("fix must say what to change, with no long dashes: %+v", u)
		}
		by[u.File+":"+strconv.Itoa(u.Line)] = u
	}
	return r, by
}

func want(t *testing.T, by map[string]Use, at string, auto bool, fix ...string) {
	t.Helper()
	u, ok := by[at]
	if !ok {
		var have []string
		for k := range by {
			have = append(have, k)
		}
		t.Errorf("no finding at %s; have %v", at, have)
		return
	}
	if u.Auto != auto {
		t.Errorf("%s: auto %v, want %v (%s)", at, u.Auto, auto, u.Fix)
	}
	has(t, at, u.Fix, fix...)
}

func TestAuthDart(t *testing.T) {
	src := "import 'package:firebase_auth/firebase_auth.dart';\n\nfinal s = ActionCodeSettings(\n  url: 'https://shop.example/finish',\n  handleCodeInApp: true,\n  dynamicLinkDomain: 'shop.page.link',\n);\n\nbool ok(String l) => FirebaseAuth.instance.isSignInWithEmailLink(l);\n"
	pub := "name: shop\ndependencies:\n  flutter:\n    sdk: flutter\n  firebase_auth: ^5.3.0\n"
	r, by := authOf(t, "flutter", File{Path: "lib/auth.dart", Content: src}, File{Path: "pubspec.yaml", Content: pub})
	want(t, by, "lib/auth.dart:6", false, "Google turns shop.page.link off on 11 January 2027", "linkDomain: 'yourapp.firebaseapp.com'", "firebase_auth 5.5.0")
	if _, ok := by["lib/auth.dart:5"]; ok {
		t.Error("handleCodeInApp next to dynamicLinkDomain is listed once, on the dynamicLinkDomain line")
	}
	if u := by["lib/auth.dart:9"]; !u.Check || !strings.Contains(u.Fix, "Keep this call") {
		t.Errorf("isSignInWithEmailLink: %+v", u)
	}
	want(t, by, "pubspec.yaml:5", false, "Change it to ^5.5.0 or newer")
	if len(r.Changes) != 0 || r.Done() {
		t.Errorf("a page.link domain is never rewritten: %+v", r.Changes)
	}
	has(t, "summary", r.Summary(), "No Firebase Dynamic Links", "Firebase Auth email links: 3 lines found, 0 rewritten, 2 to change by hand, 1 to check.", "lib/auth.dart:6", "never handles /__/auth/")
}

// a Hosting domain only changes its name, and only once the SDK is read as new enough
func TestAuthDartHostingRename(t *testing.T) {
	src := "final s = ActionCodeSettings(url: 'https://shop.example/f', handleCodeInApp: true, dynamicLinkDomain: 'shop.firebaseapp.com');\n"
	lock := "packages:\n  firebase_auth:\n    dependency: \"direct main\"\n    source: hosted\n    version: \"5.6.0\"\n"
	pub := "dependencies:\n  firebase_auth: ^5.0.0\n"
	r, by := authOf(t, "flutter", File{Path: "lib/a.dart", Content: src}, File{Path: "pubspec.yaml", Content: pub}, File{Path: "pubspec.lock", Content: lock})
	want(t, by, "lib/a.dart:1", true, "already a Hosting domain")
	has(t, "a.dart", changed(t, r, "lib/a.dart"), "linkDomain: 'shop.firebaseapp.com'")
	hasNot(t, "a.dart", changed(t, r, "lib/a.dart"), "dynamicLinkDomain")
	if !r.Done() {
		t.Errorf("nothing left:\n%s", r.Summary())
	}

	// no version to read: listed, not rewritten
	r, by = authOf(t, "flutter", File{Path: "lib/a.dart", Content: src})
	want(t, by, "lib/a.dart:1", false, "linkDomain: 'shop.firebaseapp.com' in place of dynamicLinkDomain")
	if len(r.Changes) != 0 {
		t.Errorf("rewritten with no SDK version read: %+v", r.Changes)
	}
}

// the Auth rewrite rides on top of the Dynamic Links rewrite in the same file, and a second run changes nothing
func TestAuthWithDynamicLinks(t *testing.T) {
	src := "import 'package:firebase_dynamic_links/firebase_dynamic_links.dart';\n\nfinal s = ActionCodeSettings(url: 'https://shop.example/f', handleCodeInApp: true, dynamicLinkDomain: 'shop.web.app');\nvoid f() => FirebaseDynamicLinks.instance.onLink.listen(print);\n"
	files := []File{{Path: "lib/a.dart", Content: src}, {Path: "pubspec.lock", Content: "packages:\n  firebase_auth:\n    version: \"6.1.0\"\n"}}
	r, _ := authOf(t, "flutter", files...)
	a := changed(t, r, "lib/a.dart")
	has(t, "a.dart", a, "package:clearlook/firebase.dart", "linkDomain: 'shop.web.app'")
	has(t, "summary", r.Summary(), "From Firebase Dynamic Links", "dynamicLinkDomain → linkDomain", "Firebase Auth email links: 1 lines found, 1 rewritten")
	files[0].Content = a
	if again := Plan(files, Options{Framework: "flutter", Domain: "go.shop.example", Key: "k"}); len(again.Changes) != 0 || len(again.Auth) != 0 {
		t.Errorf("twice: %+v %+v", again.Changes, again.Auth)
	}
}

func TestAuthIOS(t *testing.T) {
	sw := "import FirebaseAuth\n\nlet settings = ActionCodeSettings()\nsettings.url = URL(string: \"https://shop.example/f\")\nsettings.handleCodeInApp = true\nsettings.dynamicLinkDomain = \"shop.page.link\"\nAuth.auth().signIn(withEmail: email, link: link) { _, _ in }\n"
	objcSrc := "FIRActionCodeSettings *s = [[FIRActionCodeSettings alloc] init];\n[s setHandleCodeInApp:YES];\n[s setDynamicLinkDomain:@\"shop.page.link\"];\n"
	lock := "PODS:\n  - FirebaseAuth (10.29.0):\n    - FirebaseCore (~> 10.0)\n"
	plist := "<dict>\n  <key>FirebaseDynamicLinksCustomDomains</key>\n  <array><string>https://links.shop.example</string></array>\n</dict>\n"
	ent := "<array>\n  <string>applinks:shop.page.link</string>\n</array>\n"
	_, by := authOf(t, "ios",
		File{Path: "App/Auth.swift", Content: sw}, File{Path: "App/Auth.m", Content: objcSrc}, File{Path: "Podfile.lock", Content: lock},
		File{Path: "App/Info.plist", Content: plist}, File{Path: "App/App.entitlements", Content: ent})
	want(t, by, "App/Auth.swift:6", false, `settings.linkDomain = "yourapp.firebaseapp.com"`, "Firebase Auth 11.8.0")
	if u := by["App/Auth.swift:7"]; !u.Check {
		t.Errorf("signIn(withEmail:link:): %+v", by)
	}
	want(t, by, "App/Auth.m:3", false, `settings.linkDomain = @"yourapp.firebaseapp.com"`)
	want(t, by, "Podfile.lock:2", false, "FirebaseAuth 10.29.0 is older than 11.8.0", "pod update FirebaseAuth")
	want(t, by, "App/Info.plist:2", false, "applinks:yourapp.firebaseapp.com", "remove FirebaseDynamicLinksCustomDomains")
	want(t, by, "App/App.entitlements:2", false, "Remove applinks:shop.page.link")

	// a Hosting value on Firebase Auth 11.8.0 or newer (Swift Package Manager) is renamed
	resolved := "{\n  \"pins\" : [\n    {\n      \"identity\" : \"firebase-ios-sdk\",\n      \"location\" : \"https://github.com/firebase/firebase-ios-sdk\",\n      \"state\" : {\n        \"revision\" : \"abc\",\n        \"version\" : \"11.9.0\"\n      }\n    }\n  ]\n}\n"
	r, by := authOf(t, "ios", File{Path: "App/Auth.swift", Content: "settings.handleCodeInApp = true\nsettings.dynamicLinkDomain = \"shop.firebaseapp.com\"\n"},
		File{Path: "App.xcworkspace/xcshareddata/swiftpm/Package.resolved", Content: resolved})
	want(t, by, "App/Auth.swift:2", true)
	has(t, "Auth.swift", changed(t, r, "App/Auth.swift"), `settings.linkDomain = "shop.firebaseapp.com"`)

	// the same package too old is listed by line
	_, by = authOf(t, "ios", File{Path: "App/Auth.swift", Content: "settings.handleCodeInApp = true\n"},
		File{Path: "Package.resolved", Content: strings.Replace(resolved, "11.9.0", "10.4.0", 1)})
	want(t, by, "Package.resolved:8", false, "firebase-ios-sdk 10.4.0 is older than 11.8.0")
	want(t, by, "App/Auth.swift:1", false, `settings.linkDomain = "yourapp.firebaseapp.com"`, "next to handleCodeInApp")
}

func TestAuthAndroid(t *testing.T) {
	kt := "val settings = actionCodeSettings {\n    url = \"https://shop.example/f\"\n    handleCodeInApp = true\n    setAndroidPackageName(\"com.shop\", true, null)\n}\nfun ok(l: String) = Firebase.auth.isSignInWithEmailLink(l)\n"
	javaSrc := "ActionCodeSettings s = ActionCodeSettings.newBuilder()\n    .setUrl(\"https://shop.example/f\")\n    .setHandleCodeInApp(true)\n    .setDynamicLinkDomain(\"shop.page.link\")\n    .build();\n"
	gradle := "dependencies {\n    implementation(platform(\"com.google.firebase:firebase-bom:32.7.0\"))\n    implementation(\"com.google.firebase:firebase-auth\")\n}\n"
	manifest := "<activity>\n  <intent-filter android:autoVerify=\"true\">\n    <action android:name=\"android.intent.action.VIEW\" />\n    <data android:scheme=\"https\" android:host=\"shop.page.link\" android:pathPrefix=\"/__/auth/action\" />\n  </intent-filter>\n  <intent-filter>\n    <data android:scheme=\"https\" android:host=\"shop.page.link\" />\n  </intent-filter>\n</activity>\n"
	_, by := authOf(t, "android",
		File{Path: "app/src/main/java/com/shop/Auth.kt", Content: kt}, File{Path: "app/src/main/java/com/shop/Old.java", Content: javaSrc},
		File{Path: "app/build.gradle.kts", Content: gradle}, File{Path: "app/src/main/AndroidManifest.xml", Content: manifest})
	want(t, by, "app/src/main/java/com/shop/Auth.kt:3", false, `setLinkDomain("yourapp.firebaseapp.com")`, "Firebase Auth 23.2.0", "BoM 33.9.0")
	if u := by["app/src/main/java/com/shop/Auth.kt:6"]; !u.Check {
		t.Errorf("isSignInWithEmailLink: %+v", by)
	}
	want(t, by, "app/src/main/java/com/shop/Old.java:4", false, `.setLinkDomain("yourapp.firebaseapp.com")`)
	if _, ok := by["app/src/main/java/com/shop/Old.java:3"]; ok {
		t.Error("setHandleCodeInApp next to setDynamicLinkDomain is listed once")
	}
	want(t, by, "app/build.gradle.kts:2", false, "Firebase BoM 32.7.0 is older than 33.9.0", "Change it to 33.9.0 or newer")
	want(t, by, "app/src/main/AndroidManifest.xml:4", false, "Google turns shop.page.link off", "keep the /__/auth/ path")
	if _, ok := by["app/src/main/AndroidManifest.xml:7"]; ok {
		t.Error("a page.link intent filter with no /__/auth path is Dynamic Links, not Auth")
	}

	// Kotlin's builder on BoM 33.9.0 or newer: a Hosting value becomes the Java setter
	r, by := authOf(t, "android", File{Path: "app/src/main/java/com/shop/Auth.kt", Content: "val s = actionCodeSettings {\n    handleCodeInApp = true\n    dynamicLinkDomain = \"shop.firebaseapp.com\"\n}\n"},
		File{Path: "app/build.gradle", Content: "implementation platform('com.google.firebase:firebase-bom:33.10.0')\n"})
	want(t, by, "app/src/main/java/com/shop/Auth.kt:3", true)
	has(t, "Auth.kt", changed(t, r, "app/src/main/java/com/shop/Auth.kt"), `setLinkDomain("shop.firebaseapp.com")`)

	// a version catalog, by version.ref, and OAuth on an Auth SDK older than 20.0.0
	toml := "[versions]\nfirebaseBom = \"31.0.0\"\n\n[libraries]\nfirebase-bom = { group = \"com.google.firebase\", name = \"firebase-bom\", version.ref = \"firebaseBom\" }\nfirebase-auth = { module = \"com.google.firebase:firebase-auth\", version = \"19.4.0\" }\n"
	_, by = authOf(t, "android", File{Path: "app/src/main/java/com/shop/Sign.kt", Content: "val p = OAuthProvider.newBuilder(\"apple.com\")\nval s = actionCodeSettings { handleCodeInApp = true }\n"},
		File{Path: "gradle/libs.versions.toml", Content: toml})
	want(t, by, "gradle/libs.versions.toml:2", false, "Firebase BoM 31.0.0 is older than 33.9.0")
	want(t, by, "gradle/libs.versions.toml:6", false, "firebase-auth 19.4.0 is older than 23.2.0")

	_, by = authOf(t, "android", File{Path: "app/src/main/java/com/shop/Sign.kt", Content: "val p = OAuthProvider.newBuilder(\"apple.com\")\n"},
		File{Path: "app/build.gradle", Content: "implementation 'com.google.firebase:firebase-auth:19.4.0'\n"})
	want(t, by, "app/build.gradle:1", false, "sign in with OAuth providers", "older than 20.0.0", "Change it to 23.2.0 or newer")
}

func TestAuthJS(t *testing.T) {
	rn := "import auth from '@react-native-firebase/auth';\n\nconst settings = {\n  url: 'https://shop.example/f',\n  handleCodeInApp: true,\n  iOS: { bundleId: 'com.shop' },\n  android: { packageName: 'com.shop', installApp: true },\n};\nawait auth().sendSignInLinkToEmail(email, settings);\nif (auth().isSignInWithEmailLink(link)) await auth().signInWithEmailLink(email, link);\n"
	pkg := "{\n  \"dependencies\": {\n    \"react-native\": \"0.76.0\",\n    \"@react-native-firebase/auth\": \"^21.0.0\"\n  }\n}\n"
	_, by := authOf(t, "react-native", File{Path: "src/auth.ts", Content: rn}, File{Path: "package.json", Content: pkg})
	want(t, by, "src/auth.ts:5", false, "linkDomain: 'yourapp.firebaseapp.com'", "@react-native-firebase/auth 21.11.0")
	if u := by["src/auth.ts:10"]; !u.Check {
		t.Errorf("signInWithEmailLink: %+v", by)
	}
	want(t, by, "package.json:4", false, "Change it to ^21.11.0 or newer")

	// a web app is not affected
	web := "import { sendSignInLinkToEmail, isSignInWithEmailLink } from 'firebase/auth';\nconst s = { url: 'https://shop.example/f', handleCodeInApp: true };\nisSignInWithEmailLink(auth, location.href);\n"
	if _, by := authOf(t, "", File{Path: "web/auth.ts", Content: web}); len(by) != 0 {
		t.Errorf("web only: %+v", by)
	}

	// dynamicLinkDomain set from the web SDK for a mobile app is listed
	mob := "const s = { url: 'https://shop.example/f', handleCodeInApp: true, iOS: { bundleId: 'com.shop' }, dynamicLinkDomain: 'shop.page.link' };\n"
	_, by = authOf(t, "expo", File{Path: "app/auth.js", Content: mob})
	want(t, by, "app/auth.js:1", false, "Google turns shop.page.link off", "linkDomain: 'yourapp.firebaseapp.com'")
}

func TestAuthConfig(t *testing.T) {
	_, by := authOf(t, "", File{Path: "config/auth.yaml", Content: "# email links\ndynamic_link_domain: shop.page.link\n"},
		File{Path: "server/mail.py", Content: "s = auth.ActionCodeSettings(url, handle_code_in_app=True, dynamic_link_domain='shop.page.link')\n"},
		File{Path: "firebase.json", Content: "{\n  \"dynamicLinkDomain\": \"shop.page.link\"\n}\n"})
	want(t, by, "config/auth.yaml:2", false, "Change it to your Firebase Hosting domain", "as linkDomain")
	want(t, by, "server/mail.py:1", false, "as linkDomain")
	want(t, by, "firebase.json:2", false, "as linkDomain")
	if _, ok := by["config/auth.yaml:1"]; ok {
		t.Error("a comment is not a finding")
	}
}

func TestVersions(t *testing.T) {
	for _, c := range []struct {
		have, min string
		old       bool
	}{{"10.29.0", "11.8.0", true}, {"11.8.0", "11.8.0", false}, {"11.10", "11.8.0", false}, {"^5.3.0", "5.5.0", true}, {">=5.5.0 <7.0.0", "5.5.0", false}, {"any", "5.5.0", false}, {"33.9", "33.9.0", false}} {
		if got := older(c.have, c.min); got != c.old {
			t.Errorf("older(%q, %q) = %v", c.have, c.min, got)
		}
	}
}
