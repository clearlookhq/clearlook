using System;
using System.Collections.Generic;

namespace ClearlookSdk
{
    /// <summary>How Clearlook runs in this game. Every option has a safe default.</summary>
    [Serializable]
    public sealed class ClearlookOptions
    {
        /// <summary>Your own server when you self-host.</summary>
        public string Host = "";
        /// <summary>Catch crashes and freezes.</summary>
        public bool Crashes = true;
        /// <summary>Note taps that open WhatsApp, a call, SMS, email, Telegram or Messenger (the channel only).</summary>
        public bool ContactTaps = true;
        /// <summary>Games for children: no user id and the least crash detail.</summary>
        public bool KidsMode;
        public int FlushIntervalSec = 30;
        /// <summary>Null: debug builds count as debug (kept out of the real numbers).</summary>
        public bool? Debug;
        /// <summary>iOS: a hang is the main thread blocked this long.</summary>
        public int HangThresholdMs = 2000;
        /// <summary>Your Clearlook link domains (go.yourgame.com). Empty asks the server about any https link.</summary>
        public string[] LinkDomains = new string[0];
        /// <summary>
        /// iPhone installs from a link, opt in (off by default): the first launch looks once for the
        /// link copied on its page. Nothing else is used: no IP address, no device matching.
        /// </summary>
        public bool IosDeferral;
    }

    /// <summary>
    /// A Clearlook link that opened the game: right away (it was installed), or on the first launch
    /// after the person installed it from the link (<see cref="Deferred"/>).
    /// </summary>
    public sealed class ClearlookLink
    {
        /// <summary>The page the link points to, like https://yourgame.com/level/42.</summary>
        public string Url { get; internal set; } = "";
        /// <summary>Its path and query, ready for your own routing: /level/42.</summary>
        public string Path { get; internal set; } = "/";
        public string LinkId { get; internal set; } = "";
        /// <summary>The link's tags: source, medium, campaign.</summary>
        public IReadOnlyDictionary<string, string> Utm { get; internal set; } = new Dictionary<string, string>();
        public string Campaign { get; internal set; } = "";
        /// <summary>True when the game was installed from this link and is opening for the first time.</summary>
        public bool Deferred { get; internal set; }

        public override string ToString() => $"ClearlookLink({LinkId}, {Path}{(Deferred ? ", deferred" : "")})";
    }

    public enum InstallStatus
    {
        /// <summary>Installed from a Clearlook link: <see cref="InstallResult.Link"/> is the link.</summary>
        Attributed,
        /// <summary>Installed from the store with no link.</summary>
        Organic,
        /// <summary>Not known: <see cref="InstallResult.Reason"/> and <see cref="InstallResult.Message"/> say why and what to do.</summary>
        Unavailable,
    }

    /// <summary>
    /// Where this install came from, decided once on the first launch and the same answer after.
    /// Unavailable's reason: simulator, no_play_services, not_play_install, ios_deferral_off, network,
    /// not_first_launch, not_started or unsupported_platform (the Unity Editor, desktop, WebGL).
    /// </summary>
    public sealed class InstallResult
    {
        public InstallStatus Status { get; }
        /// <summary>The link, when <see cref="Status"/> is Attributed; otherwise null.</summary>
        public ClearlookLink Link { get; }
        /// <summary>Why it's unavailable, as a short code; otherwise null.</summary>
        public string Reason { get; }
        /// <summary>Why it's unavailable, in words, with what to do; otherwise null.</summary>
        public string Message { get; }

        InstallResult(InstallStatus status, ClearlookLink link, string reason, string message)
        {
            Status = status;
            Link = link;
            Reason = reason;
            Message = message;
        }

        public static InstallResult Attributed(ClearlookLink link) => new InstallResult(InstallStatus.Attributed, link, null, null);
        public static readonly InstallResult Organic = new InstallResult(InstallStatus.Organic, null, null, null);
        public static InstallResult Unavailable(string reason, string message) => new InstallResult(InstallStatus.Unavailable, null, reason, message);

        public override string ToString() =>
            Status == InstallStatus.Attributed ? $"Attributed({Link})" : Status == InstallStatus.Organic ? "Organic" : $"Unavailable({Reason}: {Message})";
    }

    /// <summary>What <see cref="ClearlookLinks.CreateLink"/> makes: the Firebase Dynamic Links parameters, by name.</summary>
    public sealed class LinkParams
    {
        /// <summary>Your link domain: go.yourgame.com.</summary>
        public string Domain;
        /// <summary>The page the link opens: https://yourgame.com/level/42.</summary>
        public string Link;
        public string AndroidPackage;
        public string AndroidFallback;
        public int? AndroidMinVersion;
        public string IosBundleId;
        public string IosFallback;
        public string IosMinVersion;
        public string IosScheme;
        public string AppStoreId;
        public string DesktopFallback;
        public bool SkipPreview;
        public string Title;
        public string Description;
        public string Image;
        /// <summary>source, medium, campaign (utm_ is added).</summary>
        public Dictionary<string, string> Utm;

        public LinkParams() { }

        public LinkParams(string domain, string link)
        {
            Domain = domain;
            Link = link;
        }
    }
}
