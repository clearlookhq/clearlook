using System;
using System.Collections.Generic;
using ClearlookSdk;
using UnityEngine;

// The guide's example, word for word, plus every other call, so the build proves the guide compiles.
public class GameLinks : MonoBehaviour
{
    Action stop;
    Action stopBranch;

    void Awake()
    {
        Clearlook.Init("pk_test_build_check", new ClearlookOptions { LinkDomains = new[] { "go.yourgame.com" } });
    }

    async void Start()
    {
        var first = await ClearlookLinks.GetInitialLink();
        if (first != null) Open(first.Path);
        stop = ClearlookLinks.OnLink(link => Open(link.Path));
        stopBranch = ClearlookLinks.BranchSubscribe((parameters, error) => Debug.Log(parameters.Count));

        var url = await ClearlookLinks.CreateLink(new LinkParams("go.yourgame.com", "https://yourgame.com/level/42")
        {
            Title = "Beat my score",
            Utm = new Dictionary<string, string> { ["source"] = "game", ["medium"] = "share" },
        });
        Debug.Log(ClearlookLinks.WhatsAppShareUrl(url, "Beat my score"));
        Debug.Log(ClearlookLinks.BuildLongLink(new LinkParams("go.yourgame.com", "https://yourgame.com/level/42")));
        Debug.Log(ClearlookLinks.IsAuthLink(url));

        Clearlook.SetUserId("player-1");
        var invite = await ClearlookLinks.CreateInviteLink(new LinkParams("go.yourgame.com", "https://yourgame.com/invite"));
        if (invite != null) Debug.Log(invite);
        ClearlookLinks.QualifyReferral("signup");

        var r = await ClearlookLinks.GetInstallResult();
        switch (r.Status)
        {
            case InstallStatus.Attributed: Open(r.Link.Path); break;
            case InstallStatus.Organic: break;
            case InstallStatus.Unavailable: Debug.Log($"{r.Reason}: {r.Message}"); break;
        }
        Debug.Log(ClearlookLinks.BranchParams(first).Count);
    }

    void OnDestroy()
    {
        stop?.Invoke();
        stopBranch?.Invoke();
    }

    void Open(string path) => Debug.Log("open " + path);
}
