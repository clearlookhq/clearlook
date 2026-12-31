package mcp

import (
	"context"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clearlookhq/clearlook/internal/linkmigrate"
)

/* The migration agent (Deep Links PRD A10, DL-40). A coding agent in the app's folder sends the
 * files that mention the old SDK (and pubspec.yaml or package.json, and the file with main or
 * index.js); plan_link_migration answers with each file rewritten and every line left to change by
 * hand. The agent writes them, runs the tests, and opens a pull request: it never merges, and when
 * the tests fail it says which step failed and stops. import_links brings the links themselves.
 * `platform links migrate` does all of it from a terminal. Firebase Auth code that leans on Dynamic
 * Links (dynamicLinkDomain, handleCodeInApp with no linkDomain, email link sign-in, Auth SDKs too
 * old for linkDomain) comes back in auth, by file and line; Clearlook never handles /__/auth/. */

func (s *Service) linkMigrate(srv *sdk.Server, c *caller) {
	type fileIn struct {
		Path    string `json:"path" jsonschema:"Relative to the app's folder, with forward slashes: lib/main.dart, src/App.tsx, pubspec.yaml."`
		Content string `json:"content" jsonschema:"The file's text, whole."`
	}
	type planIn struct {
		Project   string   `json:"project" jsonschema:"The project's slug, name or id."`
		App       string   `json:"app,omitempty" jsonschema:"The app's name, id, Android package or iOS bundle ID; empty when the project has one app. Its domain replaces page.link and goes into Clearlook.init."`
		Framework string   `json:"framework" jsonschema:"flutter, react-native, expo, android or ios."`
		Files     []fileIn `json:"files" jsonschema:"Every file that mentions firebase_dynamic_links, FirebaseDynamicLinks, @react-native-firebase/dynamic-links, page.link, flutter_branch_sdk, FlutterBranchSdk, react-native-branch, io.branch, BranchSDK, appsflyer or onelink, plus pubspec.yaml or package.json and the file with main() or index.js. For Firebase Auth, also every file that mentions dynamicLinkDomain, dynamic_link_domain, handleCodeInApp, SignInWithEmailLink or FirebaseDynamicLinksCustomDomains, and Podfile.lock, Package.resolved, build.gradle(.kts), libs.versions.toml, pubspec.lock, AndroidManifest.xml and *.entitlements. Search with: grep -rlE 'dynamic.?links|dynamic_?link_?domain|page\\.link|branch|appsflyer|onelink|handleCodeInApp|SignInWithEmailLink' --include=*.{dart,ts,tsx,js,jsx,kt,java,swift,m,plist,xml,yaml,py} ."`
	}
	type answer struct {
		linkmigrate.Result
		Domain string `json:"domain,omitempty"`
		Next   string `json:"next"`
	}
	add(s, srv, c, "links:read", "plan_link_migration", "Plan a move from Firebase, Branch or OneLink",
		"The migration agent: rewrites an app's code from Firebase Dynamic Links or Branch to Clearlook, for the files you send. Flutter's firebase_dynamic_links becomes package:clearlook/firebase.dart (Firebase's own names and shapes, so handlers and buildShortLink stay as they are) and page.link becomes the app's domain; Branch's session calls become ClearlookLinks.branchSession / branchSubscribe, which hand over the same +clicked_branch_link and $deeplink_path data. Calls with no one-to-one twin (native iOS and Android, building Branch links, AppsFlyer) come back by file and line with the exact change; a file with one is left whole, so the app still builds. Firebase Auth email links (sign in by link, password reset, verification) that still use a Dynamic Links domain come back in auth, by file and line with the exact change: linkDomain on a Firebase Hosting domain, and the Auth SDK version that reads it. Only a dynamicLinkDomain already on a Hosting domain, on an SDK read as new enough, is renamed for you. Changes nothing: write the files, run the tests, commit on a new branch and open a pull request. Never merge it. Bring the links over with import_links first, so old short links keep working.",
		func(ctx context.Context, in planIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			fw, err := frameworkOf(in.Framework)
			if err != nil {
				return nil, Out{}, err
			}
			if len(in.Files) == 0 {
				return nil, Out{}, fail("files_needed", "Send the app's files that mention the old SDK.", "Search the app: grep -rlE 'dynamic.?links|dynamic_?link_?domain|page\\.link|branch|appsflyer|onelink|handleCodeInApp|SignInWithEmailLink' . Then send each with pubspec.yaml or package.json and the file with main() or index.js.")
			}
			total := 0
			files := make([]linkmigrate.File, 0, len(in.Files))
			for _, f := range in.Files {
				total += len(f.Content)
				files = append(files, linkmigrate.File{Path: strings.TrimPrefix(strings.ReplaceAll(f.Path, "\\", "/"), "./"), Content: f.Content})
			}
			if total > 4<<20 {
				return nil, Out{}, fail("too_big", "Up to 4 MB of files in one call.", "Send the files that mention the old SDK, and call again for the rest.")
			}
			o := linkmigrate.Options{Framework: fw}
			if app, err := s.linkAppOf(ctx, p, in.App); err == nil {
				o.Domain = app.Domain
				var info struct {
					Key string `json:"key"`
				}
				if s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/connect", p.id), nil, &info) == nil {
					o.Key = info.Key
				}
			}
			r := linkmigrate.Plan(files, o)
			a := answer{Result: r, Domain: o.Domain,
				Next: "Write each change, then run the app's checks (Flutter: flutter pub get, flutter analyze, flutter test; React Native: install, tsc --noEmit, the test script). Commit on a new branch and open a pull request whose description lists the lines left by hand, and the Firebase Auth lines, as a checklist. Never merge it. If a check fails, say which step failed with its output and stop."}
			if o.Domain == "" {
				a.Next = "The project has no app for links yet, so page.link and Clearlook.init are left by hand: call setup_deep_links first, then this again. " + a.Next
			}
			var b strings.Builder
			b.WriteString(r.Summary())
			if len(r.Changes) > 0 {
				b.WriteString("\n\nThe files, rewritten:")
				for _, ch := range r.Changes {
					fmt.Fprintf(&b, "\n\n--- %s\n%s", ch.Path, ch.Content)
				}
			}
			b.WriteString("\n\n" + a.Next)
			return text(b.String()), Out{Project: &p, Result: a}, nil
		})
}
