using System;
using System.IO;
using System.Collections.Generic;
using System.Linq;
using System.Text.RegularExpressions;
using UnityEditor;
using UnityEditor.Build;
using UnityEditor.Build.Reporting;
using UnityEngine;
#if UNITY_ANDROID
using UnityEditor.Android;
#endif
#if UNITY_IOS
using UnityEditor.iOS.Xcode;
#endif

namespace ClearlookSdk.Editor
{
    /// <summary>The Clearlook Android SDK this package was made with (from Maven Central).</summary>
    public static class ClearlookAndroidSdk
    {
        public const string Dependency = "dev.clearlook:android:0.0.3";
    }

#if UNITY_ANDROID
    /// <summary>
    /// Android: adds the Clearlook Android SDK to the generated Gradle project, so the package's
    /// ClearlookUnity.java can call it. Problems are logged with what to change; the build goes on.
    /// </summary>
    public sealed class ClearlookAndroidBuild : IPostGenerateGradleAndroidProject
    {
        public int callbackOrder => 100;

        public void OnPostGenerateGradleAndroidProject(string path)
        {
            var dep = ClearlookAndroidSdk.Dependency;
            try
            {
                var gradle = Path.Combine(path, "build.gradle");
                if (!File.Exists(gradle))
                {
                    Debug.LogWarning($"Clearlook: no build.gradle in {path}. Add implementation '{dep}' to your unityLibrary dependencies yourself.");
                    return;
                }
                var text = File.ReadAllText(gradle);
                if (text.Contains("dev.clearlook:android")) return;
                var at = text.IndexOf("dependencies {", StringComparison.Ordinal);
                if (at < 0)
                {
                    Debug.LogWarning($"Clearlook: couldn't find the dependencies block in {gradle}. Add implementation '{dep}' to it yourself.");
                    return;
                }
                at += "dependencies {".Length;
                File.WriteAllText(gradle, text.Insert(at, $"\n    // Clearlook app links (com.clearlook.links)\n    implementation '{dep}'\n"));
            }
            catch (Exception e)
            {
                Debug.LogWarning($"Clearlook: couldn't add {dep} to the Gradle build ({e.Message}). Add it to unityLibrary's dependencies yourself.");
            }
        }
    }
#endif

    /// <summary>
    /// iOS: adds Associated Domains (applinks:) for the domains in your Clearlook.Init call, lets the
    /// Swift SDK see its small C part (a module map), links Compression and Network, and checks the
    /// minimum iOS version. Problems are logged with what to change; the build goes on.
    /// </summary>
    public sealed class ClearlookIosBuild : IPostprocessBuildWithReport
    {
        public int callbackOrder => 100;

        public void OnPostprocessBuild(BuildReport report)
        {
#if UNITY_IOS
            if (report.summary.platform != BuildTarget.iOS) return;
            try
            {
                Ios(report.summary.outputPath);
            }
            catch (Exception e)
            {
                Debug.LogWarning("Clearlook: the Xcode project wasn't set up for Clearlook (" + e.Message + "). See the package README, iOS section.");
            }
#endif
        }

#if UNITY_IOS
        static void Ios(string root)
        {
            if (Version.TryParse(PlayerSettings.iOS.targetOSVersionString, out var min) && min < new Version(15, 0))
                Debug.LogWarning("Clearlook: the iOS SDK needs iOS 15 or later. Set Player Settings > iOS > Target minimum iOS Version to 15.0.");

            // the C part of the SDK, as Unity copied it into the Xcode project from Plugins/iOS
            root = Path.GetFullPath(root);
            var header = Directory.GetFiles(root, "ClearlookCrashC.h", SearchOption.AllDirectories)
                .FirstOrDefault(f => f.Replace('\\', '/').Contains("/Clearlook/ClearlookCrashC/include/"));
            if (header == null)
            {
                Debug.LogWarning("Clearlook: the SDK's files are missing from the Xcode project. Check that Plugins/iOS in com.clearlook.links is enabled for iOS.");
                return;
            }
            var include = Path.GetDirectoryName(header).Replace('\\', '/');
            var rel = include.Substring(root.Replace('\\', '/').TrimEnd('/').Length).TrimStart('/');

            // a module map, so the Swift SDK can import its C part (import ClearlookCrashC)
            var mapDir = Path.Combine(root, "Clearlook", "ClearlookCrashC");
            Directory.CreateDirectory(mapDir);
            File.WriteAllText(Path.Combine(mapDir, "module.modulemap"),
                "module ClearlookCrashC {\n  umbrella header \"../../" + rel + "/ClearlookCrashC.h\"\n  export *\n}\n");

            var projPath = PBXProject.GetPBXProjectPath(root);
            var proj = new PBXProject();
            proj.ReadFromFile(projPath);
            var target = proj.GetUnityFrameworkTargetGuid();
            proj.AddBuildProperty(target, "SWIFT_INCLUDE_PATHS", "$(SRCROOT)/Clearlook/ClearlookCrashC");
            proj.AddBuildProperty(target, "HEADER_SEARCH_PATHS", "$(SRCROOT)/" + rel);
            proj.SetBuildProperty(target, "CLANG_ENABLE_MODULES", "YES");
            if (string.IsNullOrEmpty(proj.GetBuildPropertyForAnyConfig(target, "SWIFT_VERSION")))
                proj.SetBuildProperty(target, "SWIFT_VERSION", "5.0");
            proj.AddFrameworkToProject(target, "Compression.framework", false);
            proj.AddFrameworkToProject(target, "Network.framework", false);
            AssociatedDomains(root, proj);
            proj.WriteToFile(projPath);
        }

        /// <summary>
        /// Writes applinks: for every link domain into the app's entitlements, on every build (Replace
        /// and Append alike), keeping whatever else the file holds. The domains come from
        /// LinkDomains = new[] { "go.yourgame.com" } in the game's scripts, the same list Init gets.
        /// </summary>
        static void AssociatedDomains(string root, PBXProject proj)
        {
            var domains = LinkDomainsInScripts();
            if (domains.Count == 0)
            {
                Debug.LogWarning("Clearlook: no link domains found, so iPhones won't open links in the game. Write them as text in your Init call, like Clearlook.Init(\"pk_live_...\", new ClearlookOptions { LinkDomains = new[] { \"go.yourgame.com\" } }), and build again.");
                return;
            }
            var main = proj.GetUnityMainTargetGuid();
            var rel = proj.GetBuildPropertyForAnyConfig(main, "CODE_SIGN_ENTITLEMENTS");
            rel = string.IsNullOrEmpty(rel) ? "Unity-iPhone/Unity-iPhone.entitlements" : rel.Replace("$(SRCROOT)/", "").Replace("${SRCROOT}/", "").Trim('"');
            var file = Path.Combine(root, rel);
            var plist = new PlistDocument();
            if (File.Exists(file)) plist.ReadFromFile(file);
            const string key = "com.apple.developer.associated-domains";
            var list = plist.root.values.TryGetValue(key, out var had) && had is PlistElementArray a ? a : plist.root.CreateArray(key);
            var have = new HashSet<string>(list.values.Select(v => v.AsString()));
            foreach (var d in domains)
                if (have.Add("applinks:" + d)) list.AddString("applinks:" + d);
            Directory.CreateDirectory(Path.GetDirectoryName(file));
            plist.WriteToFile(file);
            if (string.IsNullOrEmpty(proj.FindFileGuidByProjectPath(rel))) proj.AddFile(rel, rel);
            proj.SetBuildProperty(main, "CODE_SIGN_ENTITLEMENTS", rel);
            Debug.Log("Clearlook: Associated Domains set for " + string.Join(", ", domains) + " in " + rel + ".");
        }

        static readonly Regex DomainList = new Regex(@"LinkDomains\s*=\s*new\s*(?:string\s*)?\[\s*\]\s*\{([^}]*)\}", RegexOptions.Compiled);
        static readonly Regex Quoted = new Regex("\"([^\"\\\\]+)\"", RegexOptions.Compiled);

        /// <summary>The domains written in LinkDomains = new[] { ... } in the game's scripts under Assets.</summary>
        internal static List<string> LinkDomainsInScripts()
        {
            var found = new List<string>();
            foreach (var f in Directory.GetFiles(Application.dataPath, "*.cs", SearchOption.AllDirectories))
            {
                try
                {
                    if (new FileInfo(f).Length > 1 << 20) continue;
                    var text = File.ReadAllText(f);
                    if (!text.Contains("LinkDomains")) continue;
                    foreach (Match m in DomainList.Matches(text))
                        foreach (Match q in Quoted.Matches(m.Groups[1].Value))
                        {
                            var d = q.Groups[1].Value.Trim().ToLowerInvariant();
                            if (d.StartsWith("https://")) d = d.Substring(8);
                            d = d.TrimEnd('/');
                            if (d.Length > 0 && d.Contains(".") && !found.Contains(d)) found.Add(d);
                        }
                }
                catch (Exception) { /* a file we can't read holds no domains for us */ }
            }
            return found;
        }
#endif
    }
}
