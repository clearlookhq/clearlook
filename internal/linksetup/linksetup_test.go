package linksetup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// copyApp puts a sample app in a temp folder, so the test can change it
func copyApp(t *testing.T, name string) string {
	t.Helper()
	dst := t.TempDir()
	src := filepath.Join("testdata", name)
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func file(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func has(t *testing.T, what, s string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(s, w) {
			t.Errorf("%s doesn't have %q:\n%s", what, w, s)
		}
	}
}

const domain = "tandem.clearlook.link"

func TestFlutter(t *testing.T) {
	dir := copyApp(t, "flutter")
	p, err := Detect(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Framework != Flutter || p.Name != "tandem" || p.AndroidPackage != "com.tandem.app" || p.IOSBundleID != "com.tandem.app" || p.IOSTeamID != "A1B2C3D4E5" ||
		p.Manifest != "android/app/src/main/AndroidManifest.xml" || p.Entitlements != "ios/Runner/Runner.entitlements" || p.InfoPlist != "ios/Runner/Info.plist" {
		t.Fatalf("detect: %+v", p)
	}
	ch, err := Apply(p, domain, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(ch) != 4 {
		t.Fatalf("changes: %+v", ch)
	}
	m := file(t, dir, p.Manifest)
	has(t, "manifest", m, `<intent-filter android:autoVerify="true">`, `<data android:scheme="https" android:host="tandem.clearlook.link" />`, `flutter_deeplinking_enabled`)
	// inside the activity, after the launcher filter, at its indentation
	if i, j := strings.Index(m, "android.intent.category.LAUNCHER"), strings.Index(m, "autoVerify"); !(i < j && j < strings.Index(m, "</activity>")) {
		t.Fatalf("placed wrong:\n%s", m)
	}
	has(t, "manifest", m, "\n            <intent-filter android:autoVerify")
	has(t, "entitlements", file(t, dir, p.Entitlements), "<key>com.apple.developer.associated-domains</key>", "<string>applinks:tandem.clearlook.link</string>", "<plist version=\"1.0\">")
	pbx := file(t, dir, p.PBXProj)
	if n := strings.Count(pbx, "CODE_SIGN_ENTITLEMENTS = Runner/Runner.entitlements;"); n != 3 {
		t.Fatalf("wired %d build configurations, want 3 (not the tests):\n%s", n, pbx)
	}
	has(t, "Info.plist", file(t, dir, p.InfoPlist), "<key>FlutterDeepLinkingEnabled</key>\n\t<false/>\n</dict>")

	// twice changes nothing
	if ch, _ := Apply(p, domain, false); len(ch) != 0 {
		t.Fatalf("second run changed %+v", ch)
	}
	again, _ := Detect(dir)
	if again.Entitlements != "ios/Runner/Runner.entitlements" {
		t.Fatalf("after: %+v", again)
	}
	steps := Steps(p, domain, "pk_live_abc")
	if steps[0].Run != "flutter pub add clearlook" || !strings.Contains(steps[len(steps)-1].Code, "Clearlook.init('pk_live_abc', const ClearlookOptions(linkDomains: ['tandem.clearlook.link']))") {
		t.Fatalf("steps: %+v", steps)
	}
}

func TestReactNative(t *testing.T) {
	dir := copyApp(t, "rn")
	p, err := Detect(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Framework != ReactNative || p.AndroidPackage != "com.shop" || p.IOSBundleID != "org.reactjs.native.example.Shop" || p.IOSTeamID != "Z9Y8X7W6V5" ||
		p.Entitlements != "ios/Shop/Shop.entitlements" || p.Installer != "yarn" {
		t.Fatalf("detect: %+v", p)
	}
	before := file(t, dir, p.PBXProj)
	ch, err := Apply(p, domain, false)
	if err != nil || len(ch) != 2 {
		t.Fatalf("changes: %+v %v", ch, err)
	}
	has(t, "manifest", file(t, dir, p.Manifest), `android:host="tandem.clearlook.link"`)
	if strings.Contains(file(t, dir, p.Manifest), "flutter") {
		t.Fatal("flutter switch in a React Native app")
	}
	e := file(t, dir, p.Entitlements)
	has(t, "entitlements", e, "<key>aps-environment</key>", "<string>applinks:tandem.clearlook.link</string>")
	if file(t, dir, p.PBXProj) != before {
		t.Fatal("the Xcode project changed though it already names its entitlements")
	}
	if InstallCommand(p) != "yarn add @clearlookhq/react-native && (cd ios && pod install)" {
		t.Fatal(InstallCommand(p))
	}
	// a second domain joins the same list
	Apply(p, "go.shop.example", false)
	e = file(t, dir, p.Entitlements)
	if strings.Count(e, "com.apple.developer.associated-domains") != 1 || !strings.Contains(e, "applinks:go.shop.example") {
		t.Fatalf("second domain:\n%s", e)
	}
}

func TestExpo(t *testing.T) {
	dir := copyApp(t, "expo")
	p, err := Detect(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Framework != Expo || p.Name != "Drop" || p.AndroidPackage != "com.drop.app" || p.IOSBundleID != "com.drop.app" {
		t.Fatalf("detect: %+v", p)
	}
	if ch, err := Apply(p, domain, false); err != nil || len(ch) != 1 {
		t.Fatalf("changes: %+v %v", ch, err)
	}
	src := file(t, dir, "app.json")
	// keys keep their order; the new ones are added
	if strings.Index(src, `"name"`) > strings.Index(src, `"slug"`) || strings.Index(src, `"supportsTablet"`) > strings.Index(src, `"associatedDomains"`) {
		t.Fatalf("order changed:\n%s", src)
	}
	var a struct {
		Expo struct {
			IOS struct {
				AssociatedDomains []string `json:"associatedDomains"`
				SupportsTablet    bool     `json:"supportsTablet"`
			} `json:"ios"`
			Android struct {
				IntentFilters []struct {
					AutoVerify bool `json:"autoVerify"`
					Data       []struct {
						Scheme, Host string
					} `json:"data"`
				} `json:"intentFilters"`
				AdaptiveIcon map[string]string `json:"adaptiveIcon"`
			} `json:"android"`
			Plugins []string `json:"plugins"`
		} `json:"expo"`
	}
	if err := json.Unmarshal([]byte(src), &a); err != nil {
		t.Fatal(err)
	}
	x := a.Expo
	if len(x.IOS.AssociatedDomains) != 1 || x.IOS.AssociatedDomains[0] != "applinks:"+domain || !x.IOS.SupportsTablet ||
		len(x.Android.IntentFilters) != 1 || !x.Android.IntentFilters[0].AutoVerify || x.Android.IntentFilters[0].Data[0].Host != domain ||
		x.Android.AdaptiveIcon["backgroundColor"] != "#ffffff" || len(x.Plugins) != 2 || x.Plugins[1] != "@clearlookhq/react-native" {
		t.Fatalf("app.json: %+v\n%s", x, src)
	}
	if ch, _ := Apply(p, domain, false); len(ch) != 0 {
		t.Fatalf("second run changed %+v", ch)
	}
}

func TestNotAnApp(t *testing.T) {
	if _, err := Detect(t.TempDir()); err == nil || !strings.Contains(err.Error(), "Run it in the app's own folder") {
		t.Fatal(err)
	}
}
