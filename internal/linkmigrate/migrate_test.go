package linkmigrate

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func load(t *testing.T, name string) []File {
	t.Helper()
	fs, err := Read(filepath.Join("testdata", name))
	if err != nil || len(fs) == 0 {
		t.Fatalf("read %s: %v", name, err)
	}
	return fs
}

func changed(t *testing.T, r Result, path string) string {
	t.Helper()
	for _, c := range r.Changes {
		if c.Path == path {
			return c.Content
		}
	}
	t.Fatalf("%s not changed; changes: %+v", path, r.Changes)
	return ""
}

func has(t *testing.T, what, s string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(s, w) {
			t.Errorf("%s: no %q in\n%s", what, w, s)
		}
	}
}

func hasNot(t *testing.T, what, s string, nots ...string) {
	t.Helper()
	for _, w := range nots {
		if strings.Contains(s, w) {
			t.Errorf("%s: still %q in\n%s", what, w, s)
		}
	}
}

// The PRD's sample: a Flutter app on firebase_dynamic_links moves with nothing left by hand
func TestFirebaseFlutter(t *testing.T) {
	r := Plan(load(t, "firebase_flutter"), Options{Framework: "flutter", Domain: "go.shop.example", Key: "pk_live_test"})
	if !r.Done() {
		t.Fatalf("left by hand:\n%s", r.Summary())
	}
	if len(r.From) != 1 || r.From[0] != Firebase {
		t.Errorf("from: %v", r.From)
	}
	main := changed(t, r, "lib/main.dart")
	has(t, "main.dart", main, "import 'package:clearlook/firebase.dart';",
		"WidgetsFlutterBinding.ensureInitialized();\n  await Clearlook.init('pk_live_test', const ClearlookOptions(linkDomains: ['go.shop.example']));",
		"FirebaseDynamicLinks.instance.getInitialLink()", "data.utmParameters")
	hasNot(t, "main.dart", main, "firebase_dynamic_links")
	share := changed(t, r, "lib/share.dart")
	has(t, "share.dart", share, "import 'package:clearlook/firebase.dart';", "uriPrefix: 'https://go.shop.example',")
	hasNot(t, "share.dart", share, "page.link", "firebase_dynamic_links")
	pub := changed(t, r, "pubspec.yaml")
	has(t, "pubspec", pub, "  clearlook: "+DartVersion+"\n  flutter:\n    sdk: flutter\n")
	hasNot(t, "pubspec", pub, "firebase_dynamic_links")
	if strings.Contains(r.Summary(), "By hand") {
		t.Errorf("summary: %s", r.Summary())
	}

	// running it again on the result changes nothing
	var after []File
	for _, f := range load(t, "firebase_flutter") {
		for _, c := range r.Changes {
			if c.Path == f.Path {
				f.Content = c.Content
			}
		}
		after = append(after, f)
	}
	if again := Plan(after, Options{Framework: "flutter", Domain: "go.shop.example", Key: "pk_live_test"}); len(again.Changes) != 0 {
		t.Errorf("twice: %+v", again.Changes)
	}
}

// The migrated sample builds and its test passes against this repo's Flutter SDK (set
// CLEARLOOK_FLUTTER=1; needs flutter on the PATH and the pub cache filled by sdk/flutter)
func TestFirebaseFlutterBuilds(t *testing.T) {
	if os.Getenv("CLEARLOOK_FLUTTER") != "1" {
		t.Skip("set CLEARLOOK_FLUTTER=1 to build the migrated sample")
	}
	dir := t.TempDir()
	r := Plan(load(t, "firebase_flutter"), Options{Framework: "flutter", Domain: "go.shop.example", Key: "pk_live_test"})
	for _, f := range load(t, "firebase_flutter") {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(f.Path)), 0o755)
		os.WriteFile(filepath.Join(dir, f.Path), []byte(f.Content), 0o644)
	}
	if err := Write(dir, r.Changes); err != nil {
		t.Fatal(err)
	}
	_, here, _, _ := runtime.Caller(0)
	sdk := filepath.Join(filepath.Dir(here), "..", "..", "sdk", "flutter")
	pub := filepath.Join(dir, "pubspec.yaml")
	b, _ := os.ReadFile(pub)
	os.WriteFile(pub, append(b, []byte("\ndependency_overrides:\n  clearlook:\n    path: "+sdk+"\n")...), 0o644)
	for _, args := range [][]string{{"pub", "get", "--offline"}, {"analyze", "--no-fatal-infos"}, {"test"}} {
		cmd := exec.Command("flutter", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("flutter %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
}

// Branch in React Native: the session and identity calls move, building links stays by hand, and
// so does the native Android code; react-native-branch stays until the last call is gone
func TestBranchReactNative(t *testing.T) {
	r := Plan(load(t, "branch_rn"), Options{Framework: "react-native", Domain: "go.shop.example", Key: "pk_live_test"})
	app := changed(t, r, "src/App.tsx")
	has(t, "App.tsx", app, "import { Clearlook, ClearlookLinks } from '@clearlookhq/react-native';",
		"Clearlook.setUserId(userId)", "const stop = ClearlookLinks.branchSubscribe(({ error, params }) => {",
		"ClearlookLinks.getLatestReferringParams().then")
	hasNot(t, "App.tsx", app, "react-native-branch", "branch.")
	idx := changed(t, r, "index.js")
	has(t, "index.js", idx, "import { Clearlook } from '@clearlookhq/react-native';", "Clearlook.init('pk_live_test', { linkDomains: ['go.shop.example'] });")
	pkg := changed(t, r, "package.json")
	if !json.Valid([]byte(pkg)) {
		t.Fatalf("package.json: %s", pkg)
	}
	has(t, "package.json", pkg, `"@clearlookhq/react-native": "`+RNVersion+`"`, `"react-native-branch"`)
	files := map[string]bool{}
	for _, u := range r.ByHand {
		files[u.File] = true
	}
	if !files["src/share.ts"] || !files["android/app/src/main/java/com/shop/MainActivity.kt"] || files["src/App.tsx"] {
		t.Errorf("by hand: %+v", r.ByHand)
	}
	for _, c := range r.Changes {
		if c.Path == "src/share.ts" {
			t.Error("a file with a call left by hand was changed")
		}
	}
	has(t, "summary", r.Summary(), "By hand:", "src/share.ts:4", "createBranchUniversalObject", "MainActivity.kt:3")
}

func TestForms(t *testing.T) {
	o := Options{Framework: "react-native", Domain: "go.shop.example", Key: "k"}
	for _, c := range []struct {
		name, path, src string
		auto            bool
		want            []string
	}{
		{"fdl rn", "a.ts", "import dynamicLinks from '@react-native-firebase/dynamic-links'\n\nconst l = await dynamicLinks().getInitialLink()\nconst stop = dynamicLinks().onLink((x) => go(x.url))\nconst s = await dynamicLinks().buildShortLink({ link: 'https://shop.example/a', domainUriPrefix: 'https://shop.page.link' })\n", true,
			[]string{"import { ClearlookLinks } from '@clearlookhq/react-native'\n", "await ClearlookLinks.getInitialLink()", "ClearlookLinks.onLink((x)", "ClearlookLinks.buildShortLink({", "'https://go.shop.example'"}},
		{"fdl rn through a variable", "b.ts", "import dynamicLinks from '@react-native-firebase/dynamic-links'\nconst dl = dynamicLinks()\ndl.onLink(go)\n", false, nil},
		{"fdl rn types", "c.ts", "import dynamicLinks, { FirebaseDynamicLinksTypes } from '@react-native-firebase/dynamic-links';\nfunction go(l: FirebaseDynamicLinksTypes.DynamicLink) {}\ndynamicLinks().onLink(go);\n", true,
			[]string{"import { type ClearlookLink, ClearlookLinks } from '@clearlookhq/react-native';", "l: ClearlookLink)"}},
		{"branch subscribe object", "d.ts", "import branch from 'react-native-branch'\nbranch.subscribe({ onOpenComplete: () => {} })\n", false, nil},
		{"existing clearlook import", "e.ts", "import { Clearlook } from '@clearlookhq/react-native'\nimport branch from 'react-native-branch'\nbranch.subscribe(cb)\n", true,
			[]string{"import { Clearlook, ClearlookLinks } from '@clearlookhq/react-native'", "ClearlookLinks.branchSubscribe(cb)"}},
		{"dart branch", "lib/a.dart", "import 'package:flutter_branch_sdk/flutter_branch_sdk.dart';\n\nFuture<void> start() async {\n  await FlutterBranchSdk.init(enableLogging: false, branchAttributionLevel: BranchAttributionLevel.FULL);\n  FlutterBranchSdk.initSession().listen((data) {\n    if (data.containsKey('+clicked_branch_link')) print(data['\\$deeplink_path']);\n  });\n}\n", true,
			[]string{"Future<void> start() async {\n  ClearlookLinks.instance.branchSession().listen((data) {"}},
		{"dart branch plain", "lib/b.dart", "import 'package:flutter_branch_sdk/flutter_branch_sdk.dart';\n\nFuture<void> start() async {\n  await FlutterBranchSdk.init(enableLogging: false);\n  FlutterBranchSdk.listSession().listen((data) {\n    if (data.containsKey('+clicked_branch_link')) print(data['\\$deeplink_path']);\n  });\n  FlutterBranchSdk.setIdentity('u1');\n}\n", true,
			[]string{"import 'package:clearlook/clearlook.dart';", "ClearlookLinks.instance.branchSession().listen((data) {", "Clearlook.setUserId('u1');", "print(data['\\$deeplink_path']);"}},
		{"dart fdl with prefix", "lib/c.dart", "import 'package:firebase_dynamic_links/firebase_dynamic_links.dart' as fdl;\nvoid f() => fdl.FirebaseDynamicLinks.instance.onLink.listen(print);\n", true,
			[]string{"import 'package:clearlook/firebase.dart' as fdl;"}},
		{"dart getDynamicLink", "lib/d.dart", "import 'package:firebase_dynamic_links/firebase_dynamic_links.dart';\nFuture<void> f(Uri u) async { await FirebaseDynamicLinks.instance.getDynamicLink(u); }\n", false, nil},
		{"swift", "ios/App.swift", "import FirebaseDynamicLinks\n", false, nil},
	} {
		fw := o
		if strings.HasSuffix(c.path, ".dart") {
			fw.Framework = "flutter"
		}
		r := Plan([]File{{Path: c.path, Content: c.src}}, Options{Framework: fw.Framework, Domain: fw.Domain, Key: fw.Key})
		var got string
		for _, ch := range r.Changes {
			if ch.Path == c.path {
				got = ch.Content
			}
		}
		byHand := false
		for _, u := range r.ByHand {
			if u.File == c.path {
				byHand = true
				if u.Fix == "" {
					t.Errorf("%s: a by-hand line with no fix: %+v", c.name, u)
				}
			}
		}
		if c.auto && (got == "" || byHand) {
			t.Errorf("%s: not rewritten:\n%s", c.name, r.Summary())
			continue
		}
		if !c.auto && (got != "" || !byHand) {
			t.Errorf("%s: should be left by hand, got:\n%s\n%s", c.name, got, r.Summary())
			continue
		}
		has(t, c.name, got, c.want...)
	}
}

func TestNoDomain(t *testing.T) {
	r := Plan(load(t, "firebase_flutter"), Options{Framework: "flutter"})
	if r.Done() {
		t.Fatal("page.link with no domain is by hand")
	}
	has(t, "summary", r.Summary(), "lib/share.dart", "page.link", "platform links init")
}
