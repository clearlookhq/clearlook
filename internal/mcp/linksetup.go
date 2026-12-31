package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clearlookhq/clearlook/internal/linksetup"
)

/* One-prompt setup (Deep Links PRD A1, DL-35). A coding agent in the app's folder reads its IDs
 * (build.gradle, project.pbxproj, app.json), then:
 *
 *   setup_deep_links      registers the app with Clearlook after the person confirms (a free
 *                         <name>.clearlook.link domain unless one is named) and answers with
 *                         every change to make, file by file, with the exact text
 *   get_deep_link_setup   the same steps for an app that is already there
 *   test_link_setup       then checks the result the way phones do
 *
 * `clearlook links init` does the same from a terminal and changes the files itself. */

var frameworks = []string{linksetup.Flutter, linksetup.ReactNative, linksetup.Expo, linksetup.Android, linksetup.IOS}

func frameworkOf(s string) (string, error) {
	f := strings.ToLower(strings.TrimSpace(s))
	if alias, ok := map[string]string{"rn": linksetup.ReactNative, "reactnative": linksetup.ReactNative, "react native": linksetup.ReactNative,
		"kotlin": linksetup.Android, "java": linksetup.Android, "swift": linksetup.IOS, "swiftui": linksetup.IOS, "flutterflow": linksetup.Flutter}[f]; ok {
		f = alias
	}
	for _, x := range frameworks {
		if f == x {
			return x, nil
		}
	}
	return "", fail("framework_needed", "Say which framework the app uses.", "Pass framework: flutter, react-native, expo, android or ios. pubspec.yaml means flutter; package.json with expo and no ios or android folder means expo; with react-native, react-native.")
}

type setupAnswer struct {
	App       linkApp           `json:"app"`
	Framework string            `json:"framework"`
	Key       string            `json:"key"`
	Steps     []linksetup.Step  `json:"steps"`
	Files     map[string]string `json:"files"`
	Next      string            `json:"next"`
}

func (s *Service) setupSteps(ctx context.Context, p ProjectRef, app linkApp, fw string) (setupAnswer, error) {
	var info struct {
		Key string `json:"key"`
	}
	if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/connect", p.id), nil, &info); err != nil {
		return setupAnswer{}, err
	}
	var full struct {
		Apps []struct {
			ID    string            `json:"id"`
			Files map[string]string `json:"files"`
		} `json:"apps"`
	}
	s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/link-apps", p.id), nil, &full)
	files := map[string]string{}
	for _, a := range full.Apps {
		if a.ID == app.ID {
			files = a.Files
		}
	}
	proj := linksetup.Project{Framework: fw, AndroidPackage: app.AndroidPackage, IOSBundleID: app.IOSBundleID}
	return setupAnswer{App: app, Framework: fw, Key: info.Key, Steps: linksetup.Steps(proj, app.Domain, info.Key), Files: files,
		Next: "Make the changes, build the app onto a phone or emulator, then call test_link_setup. Commit them on a branch and open a pull request with its result."}, nil
}

func (a setupAnswer) words() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s on %s (%s).\n", clean(a.App.Name), a.App.Domain, linksetup.Names[a.Framework])
	for i, st := range a.Steps {
		fmt.Fprintf(&b, "\n%d. %s", i+1, st.Title)
		if st.File != "" {
			fmt.Fprintf(&b, ", in %s", st.File)
		}
		b.WriteString("\n")
		if st.Run != "" {
			fmt.Fprintf(&b, "   Run: %s\n", st.Run)
		}
		if st.Code != "" {
			b.WriteString("```\n" + st.Code + "\n```\n")
		}
		if st.Note != "" {
			b.WriteString("   " + st.Note + "\n")
		}
	}
	if len(a.Files) > 0 {
		b.WriteString("\nClearlook serves ")
		var fs []string
		for _, u := range a.Files {
			fs = append(fs, u)
		}
		b.WriteString(strings.Join(fs, " and ") + " already. Nothing to upload.\n")
	}
	b.WriteString("\n" + a.Next)
	return b.String()
}

var labelClean = regexp.MustCompile(`[^a-z0-9-]+`)

func freeLabel(name string) string {
	l := strings.Trim(labelClean.ReplaceAllString(strings.ToLower(strings.ReplaceAll(name, " ", "-")), ""), "-")
	if len(l) > 32 {
		l = strings.Trim(l[:32], "-")
	}
	return l
}

func (s *Service) linkSetup(srv *sdk.Server, c *caller) {
	type getIn struct {
		Project   string `json:"project" jsonschema:"The project's slug, name or id."`
		App       string `json:"app,omitempty" jsonschema:"The app's name, id, Android package or iOS bundle ID; empty when the project has one app."`
		Framework string `json:"framework" jsonschema:"flutter, react-native, expo, android or ios."`
	}
	add(s, srv, c, "links:read", "get_deep_link_setup", "Deep link setup steps",
		"Every change an app needs for Clearlook app links, file by file with the exact text: the SDK, the Android intent filter, the iOS Associated Domain, Flutter's switches or Expo's app.json, and the start-up code with the project's key and domain. For an app already added; setup_deep_links adds one.",
		func(ctx context.Context, in getIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			fw, err := frameworkOf(in.Framework)
			if err != nil {
				return nil, Out{}, err
			}
			app, err := s.linkAppOf(ctx, p, in.App)
			if err != nil {
				return nil, Out{}, err
			}
			a, err := s.setupSteps(ctx, p, app, fw)
			if err != nil {
				return nil, Out{}, err
			}
			return text(a.words()), Out{Project: &p, Result: a}, nil
		})

	type setupIn struct {
		Project        string   `json:"project" jsonschema:"The project's slug, name or id."`
		Framework      string   `json:"framework" jsonschema:"flutter, react-native, expo, android or ios."`
		Name           string   `json:"name" jsonschema:"The app's name, as people know it."`
		AndroidPackage string   `json:"android_package,omitempty" jsonschema:"applicationId in android/app/build.gradle(.kts), or expo.android.package in app.json."`
		AndroidSHA256  []string `json:"android_sha256,omitempty" jsonschema:"SHA-256 signing fingerprints. Debug: keytool -list -v -keystore ~/.android/debug.keystore -alias androiddebugkey -storepass android. Release: Play Console, Test and release, App integrity, App signing key."`
		IOSBundleID    string   `json:"ios_bundle_id,omitempty" jsonschema:"PRODUCT_BUNDLE_IDENTIFIER of the app target in project.pbxproj, or expo.ios.bundleIdentifier."`
		IOSTeamID      string   `json:"ios_team_id,omitempty" jsonschema:"DEVELOPMENT_TEAM in project.pbxproj: 10 letters and numbers."`
		IOSAppStoreID  string   `json:"ios_app_store_id,omitempty" jsonschema:"The number in the App Store address, once the app is listed."`
		Domain         string   `json:"domain,omitempty" jsonschema:"A domain already live on the project; empty uses a free <name>.clearlook.link."`
		confirmIn
	}
	addWrite(s, srv, c, "setup_deep_links", "Set up deep links for an app",
		"One-prompt setup: adds the app to Clearlook (after the user confirms), which then serves its apple-app-site-association and assetlinks.json, and answers with every change to make in the app, file by file with the exact text. If the app is already there it is used as it is. Read the IDs from the app's files first (build.gradle, project.pbxproj, app.json). Afterwards make the changes, build the app onto a phone or emulator and call test_link_setup.", false,
		func(ctx context.Context, in setupIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			fw, err := frameworkOf(in.Framework)
			if err != nil {
				return plan{}, err
			}
			if in.AndroidPackage == "" && in.IOSBundleID == "" {
				return plan{}, fail("ids_needed", "Give the Android package, the iOS bundle ID or both.", "android_package is applicationId in android/app/build.gradle; ios_bundle_id is PRODUCT_BUNDLE_IDENTIFIER in ios/*.xcodeproj/project.pbxproj (app.json for Expo).")
			}
			if existing, err := s.linkAppOf(ctx, p, orStr(in.AndroidPackage, in.IOSBundleID)); err == nil {
				return plan{Project: p, Says: fmt.Sprintf("Use %s, already added on %s, and give the %s steps", q(existing.Name), existing.Domain, linksetup.Names[fw]),
					Fields: []field{{Key: "existing", Title: "App", Default: existing.ID, Required: true}, {Key: "framework", Title: "Framework", Default: fw, Choices: frameworks, Required: true}}}, nil
			}
			name := strings.TrimSpace(in.Name)
			if name == "" {
				return plan{}, fail("name_needed", "Give the app a name.", "Pass name: what people call the app, like Tandem.")
			}
			where := in.Domain
			if where == "" {
				where = freeLabel(name) + " (a free link domain)"
			}
			return plan{Project: p, Says: fmt.Sprintf("Add %s to %s for app links on %s", q(name), p.Name, where),
				Fields: []field{{Key: "name", Title: "Name", Default: name, Required: true}, {Key: "framework", Title: "Framework", Default: fw, Choices: frameworks, Required: true},
					{Key: "android_package", Title: "Android package", Default: in.AndroidPackage}, {Key: "android_sha256", Title: "Android SHA-256 fingerprints (comma between)", Default: strings.Join(in.AndroidSHA256, ",")},
					{Key: "ios_bundle_id", Title: "iOS bundle ID", Default: in.IOSBundleID}, {Key: "ios_team_id", Title: "iOS Team ID", Default: in.IOSTeamID},
					{Key: "ios_app_store_id", Title: "App Store ID", Default: in.IOSAppStoreID}, {Key: "domain", Title: "Domain (empty: free)", Default: in.Domain}}}, nil
		},
		func(ctx context.Context, pl plan, _ setupIn, v map[string]string) (string, string, error) {
			fw, err := frameworkOf(v["framework"])
			if err != nil {
				return "", "", err
			}
			var app linkApp
			if id := v["existing"]; id != "" {
				if app, err = s.linkAppOf(ctx, pl.Project, id); err != nil {
					return "", "", err
				}
			} else {
				body := map[string]any{"name": v["name"], "android_package": v["android_package"], "ios_bundle_id": v["ios_bundle_id"], "ios_team_id": v["ios_team_id"], "ios_app_store_id": v["ios_app_store_id"]}
				var fps []string
				for _, f := range strings.Split(v["android_sha256"], ",") {
					if f = strings.TrimSpace(f); f != "" {
						fps = append(fps, f)
					}
				}
				body["android_sha256"] = fps
				if v["domain"] != "" {
					body["domain"] = v["domain"]
				} else {
					body["subdomain"] = freeLabel(v["name"])
				}
				var made json.RawMessage
				if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/link-apps", pl.Project.id), body, &made); err != nil {
					return "", "", err
				}
				json.Unmarshal(made, &app)
			}
			a, err := s.setupSteps(ctx, pl.Project, app, fw)
			if err != nil {
				return "", "", err
			}
			return a.words(), app.ID, nil
		})
}
