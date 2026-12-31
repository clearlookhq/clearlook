---
title: Unity
nav: Unity
description: Open the right place in a Unity game from a link, on Android and iPhone, in about fifteen minutes. Replaces Firebase Dynamic Links in Unity.
icon: smartphone
order: 25.36
---

# App links in Unity

## Before you start

Add the app under **Links › App links** in Clearlook. Below, swap `go.yourgame.com` for its domain. Unity 2021.3 or later, building for Android or iOS.

## 1. Install

Open **Window › Package Manager**, press **+**, pick **Add package from git URL** and paste:

```
https://github.com/clearlookhq/clearlook-unity.git
```

The package adds the Clearlook Android SDK to your Gradle build and sets up the Xcode project for you on every build, Associated Domains included. It adds no other packages.

## 2. Tell Android and iPhone about the domain

On Android, turn on **Player Settings › Android › Publishing Settings › Custom Main Manifest**, then add this inside the `UnityPlayerActivity` activity in `Assets/Plugins/Android/AndroidManifest.xml`:

```xml
<intent-filter android:autoVerify="true">
  <action android:name="android.intent.action.VIEW" />
  <category android:name="android.intent.category.DEFAULT" />
  <category android:name="android.intent.category.BROWSABLE" />
  <data android:scheme="https" android:host="go.yourgame.com" />
</intent-filter>
```

`android:autoVerify="true"` makes Android open the game straight away, without asking which app to use. Clearlook serves the `assetlinks.json` file Android checks.

On iPhone, set **Player Settings › iOS › Target minimum iOS Version** to 15.0. That's all: each build adds `applinks:go.yourgame.com` to the Xcode project's Associated Domains, from the `LinkDomains` you pass to `Init` in step 3. The Console says which domains it added. Write the domains as text in that line, because the build reads them from your script.

## 3. Open the right place

```csharp
using System;
using ClearlookSdk;
using UnityEngine;

public class GameLinks : MonoBehaviour
{
    Action stop;

    void Awake()
    {
        Clearlook.Init("pk_live_...", new ClearlookOptions { LinkDomains = new[] { "go.yourgame.com" } });
    }

    async void Start()
    {
        var first = await ClearlookLinks.GetInitialLink();
        if (first != null) Open(first.Path);
        stop = ClearlookLinks.OnLink(link => Open(link.Path));
    }

    void OnDestroy() => stop?.Invoke();

    void Open(string path) { /* load a scene or open a screen */ }
}
```

Put this on an object in the first scene and call `Init` once. Clearlook reads Unity's own `Application.absoluteURL` and `Application.deepLinkActivated`, so add nothing else. Every answer arrives on the main thread. `stop()` stops listening, here when the object goes away.

`link.Path` is the page's path and query, like `/level/42?team=red`. Load a scene or open a screen from it.

## 4. Make links

```csharp
var url = await ClearlookLinks.CreateLink(new LinkParams("go.yourgame.com", "https://yourgame.com/level/42")
{
    Title = "Beat my score",
    Utm = new Dictionary<string, string> { ["source"] = "game", ["medium"] = "share" },
});
```

When the server can't be reached, `CreateLink` gives the long form of the link, which opens the same place.

To send it on WhatsApp, call `Application.OpenURL(ClearlookLinks.WhatsAppShareUrl(url, "Beat my score"))`. WhatsApp opens with the message ready and the player picks the chat.

## 5. Invites

```csharp
Clearlook.SetUserId(player.Id); // after log in: your game's own id, never an email
var invite = await ClearlookLinks.CreateInviteLink(new LinkParams("go.yourgame.com", "https://yourgame.com/invite"));
if (invite != null) Share(invite);

// on the invitee's phone, when they do the thing you reward
ClearlookLinks.QualifyReferral("signup");
```

See [Referrals](/app-links/referrals).

## 6. Try it on a phone

Install the build, press **Test my setup** and **Make a test link** under **Links › App links**, and scan the code with each phone. The page shows **Opened the app** within a few seconds.

```csharp
var r = await ClearlookLinks.GetInstallResult();
switch (r.Status)
{
    case InstallStatus.Attributed: Open(r.Link.Path); break;
    case InstallStatus.Organic: ShowWelcome(); break;
    case InstallStatus.Unavailable: Debug.Log($"{r.Reason}: {r.Message}"); break;
}
```

On an emulator or the Simulator the reason is `simulator`. In the Unity Editor it is `unsupported_platform`: app links work only in Android and iOS builds. See [Where an install came from](/deep-links#where-an-install-came-from).

iPhone installs from a link are off by default. To turn them on, set `IosDeferral = true` in `ClearlookOptions` and read [iPhone installs, one tap](/deep-links#iphone-installs-one-tap-opt-in).

## Coming from Firebase Dynamic Links or Branch

| Before | Clearlook |
|---|---|
| `DynamicLinks.DynamicLinkReceived += OnLink` | `ClearlookLinks.OnLink(OnLink)` (returns stop) |
| `args.ReceivedDynamicLink.Url` | `link.Url`, or `link.Path` |
| `DynamicLinks.GetShortLinkAsync(components)` | `ClearlookLinks.CreateLink(new LinkParams(domain, link) { AndroidPackage, IosBundleId, Title, ... })` |
| `components.LongDynamicLink` | `ClearlookLinks.BuildLongLink(params)` |
| `Branch.initSession((parameters, error) => use(parameters))` | `ClearlookLinks.BranchSubscribe((parameters, error) => use(parameters))`: `parameters` has Branch's keys, like `~campaign` and `$deeplink_path`, and returns stop |
| `Branch.getLatestReferringParams()` | `ClearlookLinks.BranchParams(await ClearlookLinks.GetInitialLink())` |
| Branch referral links | `ClearlookLinks.CreateInviteLink` and `QualifyReferral`, in step 5 |

Remove the Firebase Dynamic Links or Branch package. Leave Firebase Auth as it is: see [Firebase Auth email links](/app-links/auth). `platform links migrate` ([install it](/cli)) brings your Branch links over with their short names: see [Coming from Branch or AppsFlyer](/deep-links#coming-from-branch-or-appsflyer).
