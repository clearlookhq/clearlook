# Clearlook Links for Unity

Open the right place in your game from a link, find out which link an install came from, and make short links and invites. It replaces Firebase Dynamic Links. No advertising IDs, no device IDs, and no matching on IP address or browser.

Full guide: [docs.clearlook.dev/app-links/unity](https://docs.clearlook.dev/app-links/unity)

## Install

In Unity, open **Window › Package Manager**, press **+**, pick **Add package from git URL** and paste:

```
https://github.com/clearlookhq/clearlook-unity.git
```

Unity 2021.3 or later. Android and iOS builds. In the Editor and on other platforms every call is a quiet no-op.

## Use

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

Links come from Unity's own `Application.absoluteURL` and `Application.deepLinkActivated`. Add nothing else.

| Call | What it gives |
|---|---|
| `ClearlookLinks.GetInitialLink()` | The link that opened the game, or null a few seconds after `Init` |
| `ClearlookLinks.OnLink(fn)` | Every link while the game runs. Returns the way to stop |
| `ClearlookLinks.GetInstallResult()` | `Attributed` with the link, `Organic`, or `Unavailable` with `Reason` and `Message` |
| `ClearlookLinks.CreateLink(params)` | A short link, or the long one when the server can't be reached |
| `ClearlookLinks.CreateInviteLink(params)` | An invite link for the signed in player (`Clearlook.SetUserId` first), or null |
| `ClearlookLinks.QualifyReferral("signup")` | The invitee did the thing you reward |

Every call is safe: it never throws into the game. A problem comes back as null, the long link, or an `Unavailable` result whose message says what to fix.

## Android

The package adds `dev.clearlook:android` from Maven Central to the Gradle build. Add the intent filter for your link domain, as in the [Android guide](https://clearlook.dev/app-links/android), to a custom main manifest (**Player Settings › Publishing Settings › Custom Main Manifest**).

## iOS

Set **Player Settings › iOS › Target minimum iOS Version** to 15.0. Each build adds `applinks:` for the `LinkDomains` written in your `Init` call to the Xcode project's Associated Domains, so there is nothing to add in Xcode. iPhone installs from a link are off by default: turn them on with `IosDeferral = true`. Then the first launch reads the link copied on its page, once. Nothing else is used.

## For maintainers

`Tools~/sync-core.sh` copies the iOS SDK from `sdk/ios` into `Plugins/iOS/Clearlook`. `Tools~/gen-meta.sh` writes the `.meta` files Unity needs for new files. Run both after changing `sdk/ios`.
