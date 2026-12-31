using System;
using System.IO;
using System.Linq;
using UnityEditor;
using UnityEditor.Build.Reporting;
using UnityEditor.SceneManagement;
using UnityEngine;

// Called by game-ci/unity-builder (buildMethod): makes a one-object scene with GameLinks and builds it
// to -customBuildPath for the active target. Any error fails the job.
public static class CiBuild
{
    public static void Build()
    {
        var args = Environment.GetCommandLineArgs();
        string Arg(string name)
        {
            var i = Array.IndexOf(args, name);
            return i >= 0 && i + 1 < args.Length ? args[i + 1] : null;
        }
        var target = EditorUserBuildSettings.activeBuildTarget;
        var output = Arg("-customBuildPath") ?? Path.Combine("build", target.ToString(), target == BuildTarget.Android ? "game.apk" : "game");

        var scene = EditorSceneManager.NewScene(NewSceneSetup.EmptyScene, NewSceneMode.Single);
        new GameObject("Links").AddComponent<GameLinks>();
        Directory.CreateDirectory("Assets/Scenes");
        EditorSceneManager.SaveScene(scene, "Assets/Scenes/Main.unity");

        PlayerSettings.SetApplicationIdentifier(target == BuildTarget.iOS ? BuildTargetGroup.iOS : BuildTargetGroup.Android, "com.yourgame.buildcheck");
        PlayerSettings.Android.minSdkVersion = AndroidSdkVersions.AndroidApiLevel24; // the Clearlook Android SDK's lowest
        PlayerSettings.iOS.targetOSVersionString = "15.0";
        PlayerSettings.iOS.sdkVersion = iOSSdkVersion.DeviceSDK;

        var report = BuildPipeline.BuildPlayer(new BuildPlayerOptions
        {
            scenes = new[] { "Assets/Scenes/Main.unity" },
            locationPathName = output,
            target = target,
            options = BuildOptions.None,
        });
        var s = report.summary;
        Debug.Log($"CiBuild: {s.result}, {s.totalErrors} errors, {s.totalWarnings} warnings, {s.totalSize} bytes at {output}");
        foreach (var m in report.steps.SelectMany(x => x.messages).Where(m => m.type == LogType.Error || m.type == LogType.Exception))
            Debug.LogError("CiBuild: " + m.content);
        EditorApplication.Exit(s.result == BuildResult.Succeeded ? 0 : 1);
    }
}
