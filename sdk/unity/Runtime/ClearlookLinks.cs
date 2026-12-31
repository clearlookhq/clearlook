using System;
using System.Collections.Generic;
using System.Globalization;
using System.Linq;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using UnityEngine;

namespace ClearlookSdk
{
    /// <summary>
    /// Clearlook links, named as in Firebase Dynamic Links, the same on every Clearlook SDK.
    /// <code>
    /// var first = await ClearlookLinks.GetInitialLink(); if (first != null) Open(first.Path);
    /// var stop = ClearlookLinks.OnLink(link => Open(link.Path));
    /// var url = await ClearlookLinks.CreateLink(new LinkParams("go.yourgame.com", "https://yourgame.com/level/42"));
    /// var invite = await ClearlookLinks.CreateInviteLink(new LinkParams("go.yourgame.com", "https://yourgame.com/invite"));
    /// </code>
    /// Links come from Unity's own Application.absoluteURL and Application.deepLinkActivated, so add
    /// nothing else. Every answer arrives on the main thread. Nothing here throws.
    /// </summary>
    public static partial class ClearlookLinks
    {
        /// <summary>How long GetInitialLink waits after Init for the opening link (Play's referrer can take a moment).</summary>
        public const int LaunchWindowMs = 6000;
        /// <summary>The same link handed over twice within this long reaches the game once.</summary>
        public const int DedupeMs = 2000;

        internal const string UnsupportedMessage =
            "App links work in Android and iOS builds, not in the Unity Editor or on this platform. Build to a phone or emulator to try them.";
        const string NotStartedMessage =
            "Clearlook.Init hasn't run yet. Call it as the game starts (in Awake of your first scene), then ask again.";

        static readonly TaskCompletionSource<ClearlookLink> first = new TaskCompletionSource<ClearlookLink>();
        static readonly List<Action<ClearlookLink>> listeners = new List<Action<ClearlookLink>>();
        static INative native;
        static bool noNative;
        static string lastKey;
        static DateTime lastAt;

        /* ── started by Clearlook.Init ── */

        internal static void StartWithoutNative()
        {
            noNative = true;
            first.TrySetResult(null);
        }

        internal static void Start(INative n)
        {
            native = n;
            // every link the native SDK resolves: the opening one, later ones, an install's link
            n.OnLink(json => MainThread.Post(() =>
            {
                var l = Json.ToLink(Json.Parse(json));
                if (l != null) Emit(l);
            }));
            // the link the game was opened with, or installed from (Play's referrer, the iPhone copy)
            n.GetInitialLink(json => MainThread.Post(() => first.TrySetResult(Json.ToLink(Json.Parse(json)))));
            Task.Delay(LaunchWindowMs + 1000).ContinueWith(_ => MainThread.Post(() => first.TrySetResult(null)));
            // Unity's own deep link API hands over the links; the native SDK resolves and records each once
            try
            {
                var opened = Application.absoluteURL;
                if (!string.IsNullOrEmpty(opened)) Handle(opened);
                Application.deepLinkActivated += Handle;
            }
            catch (Exception e)
            {
                Debug.LogWarning("Clearlook: listening for links failed. " + e.Message);
            }
        }

        static void Handle(string url)
        {
            try
            {
                if (native == null || url == null || !url.StartsWith("https://") || IsAuthLink(url)) return;
                native.HandleLink(url, _ => { }); // the answer comes through OnLink
            }
            catch (Exception e)
            {
                Debug.LogWarning("Clearlook: a link ignored. " + e.Message);
            }
        }

        static void Emit(ClearlookLink l)
        {
            var key = $"{l.LinkId}|{l.Path}|{l.Deferred}";
            var now = DateTime.UtcNow;
            var again = key == lastKey && (now - lastAt).TotalMilliseconds < DedupeMs;
            lastKey = key;
            lastAt = now;
            if (again) return;
            Action<ClearlookLink>[] all;
            lock (listeners) all = listeners.ToArray();
            foreach (var cb in all)
            {
                try { cb(l); }
                catch (Exception e) { Debug.LogWarning("Clearlook: an OnLink listener threw. " + e); }
            }
        }

        static Task<string> Ask(Action<Action<string>> f)
        {
            var t = new TaskCompletionSource<string>();
            try { f(json => MainThread.Post(() => t.TrySetResult(json))); }
            catch (Exception) { t.TrySetResult("null"); }
            return t.Task;
        }

        /* ── the API ── */

        /// <summary>
        /// The link that opened the game (or that it was installed from), or null a few seconds after
        /// Init. The same answer every time. Null at once in the Editor and on other platforms.
        /// </summary>
        public static Task<ClearlookLink> GetInitialLink() => first.Task;

        /// <summary>
        /// Where this install came from: Attributed with its link, Organic, or Unavailable with a
        /// reason and a message. Waits for the first launch to find out; the same answer after.
        /// </summary>
        public static async Task<InstallResult> GetInstallResult()
        {
            if (noNative) return InstallResult.Unavailable("unsupported_platform", UnsupportedMessage);
            var notStarted = InstallResult.Unavailable("not_started", NotStartedMessage);
            if (native == null) return notStarted;
            var r = Json.ToInstallResult(Json.Parse(await Ask(native.InstallResult)), notStarted);
            return r.Reason == "not_started" ? notStarted : r;
        }

        /// <summary>Every Clearlook link that opens the game while it runs, on the main thread. Returns the way to stop listening.</summary>
        public static Action OnLink(Action<ClearlookLink> listener)
        {
            if (listener == null) return () => { };
            lock (listeners) listeners.Add(listener);
            return () => { lock (listeners) listeners.Remove(listener); };
        }

        /// <summary>A short link, or the long form when it can't be made short (it works the same).</summary>
        public static async Task<string> CreateLink(LinkParams p, bool shortLink = true)
        {
            string long_;
            try { long_ = BuildLongLink(p); }
            catch (Exception) { Debug.LogWarning("Clearlook: CreateLink needs a LinkParams with Domain and Link."); return ""; }
            if (!shortLink || native == null) return long_;
            var s = Json.Parse(await Ask(cb => native.CreateLink(long_, cb))) as string;
            return s != null && s.StartsWith("https://") ? s : long_;
        }

        /// <summary>
        /// The referral kit: a link that invites someone on behalf of the player signed in
        /// (Clearlook.SetUserId first). The same player and page always get the same link. Null when
        /// there's no user id yet or the server can't be reached: don't share a plain link then.
        /// </summary>
        public static async Task<string> CreateInviteLink(LinkParams p)
        {
            if (native == null) return null;
            string long_;
            try { long_ = BuildLongLink(p); }
            catch (Exception) { Debug.LogWarning("Clearlook: CreateInviteLink needs a LinkParams with Domain and Link."); return null; }
            var s = Json.Parse(await Ask(cb => native.InviteLink(long_, cb))) as string;
            return s != null && s.StartsWith("https://") ? s : null;
        }

        /// <summary>
        /// The invitee did the thing you reward (default "signup"): their inviter is credited, once.
        /// It waits and retries when offline. For rewards worth money, confirm from your server too.
        /// </summary>
        public static void QualifyReferral(string ev = "signup")
        {
            try { native?.QualifyReferral(string.IsNullOrEmpty(ev) ? "signup" : ev); }
            catch (Exception e) { Debug.LogWarning("Clearlook: QualifyReferral ignored. " + e.Message); }
        }

        /* ── made on the device, the same bytes as every Clearlook SDK ── */

        /// <summary>www-form encoding: RFC 3986 unreserved characters stay, a space is +.</summary>
        static string Enc(string s) => Uri.EscapeDataString(s).Replace("%20", "+");

        /// <summary>The long form, built on the device: the parameters Firebase Dynamic Links used.</summary>
        public static string BuildLongLink(LinkParams p)
        {
            if (p == null || string.IsNullOrEmpty(p.Domain) || string.IsNullOrEmpty(p.Link)) throw new ArgumentException("LinkParams needs Domain and Link");
            var q = new List<KeyValuePair<string, string>> { new KeyValuePair<string, string>("link", p.Link) };
            void Put(string k, string v)
            {
                if (!string.IsNullOrEmpty(v)) q.Add(new KeyValuePair<string, string>(k, v));
            }
            Put("apn", p.AndroidPackage);
            Put("afl", p.AndroidFallback);
            Put("amv", p.AndroidMinVersion?.ToString(CultureInfo.InvariantCulture));
            Put("ibi", p.IosBundleId);
            Put("ifl", p.IosFallback);
            Put("imv", p.IosMinVersion);
            Put("ius", p.IosScheme);
            Put("isi", p.AppStoreId);
            Put("ofl", p.DesktopFallback);
            if (p.SkipPreview) Put("efr", "1");
            Put("st", p.Title);
            Put("sd", p.Description);
            Put("si", p.Image);
            if (p.Utm != null)
                foreach (var k in p.Utm.Keys.OrderBy(k => k, StringComparer.Ordinal))
                    Put(k.StartsWith("utm_") ? k : "utm_" + k, p.Utm[k]);
            var host = Regex.Replace(p.Domain, "^https?://", "").Split('/')[0];
            return "https://" + host + "/?" + string.Join("&", q.Select(kv => Enc(kv.Key) + "=" + Enc(kv.Value)));
        }

        /// <summary>Firebase Auth's email links (/__/auth/...) stay with Firebase Auth: Clearlook never handles them.</summary>
        public static bool IsAuthLink(string url)
        {
            if (string.IsNullOrEmpty(url)) return false;
            var path = Regex.Replace(url, "^[a-zA-Z]+://[^/]*", "").Split('?', '#')[0];
            return path == "/__/auth" || path.StartsWith("/__/auth/");
        }

        /// <summary>
        /// A wa.me address that opens WhatsApp with the message and link ready to send; the player
        /// picks the chat, or <paramref name="to"/> (a number with its country code) names one. Open
        /// it with Application.OpenURL. Put {link} in the message to place the link inside it.
        /// </summary>
        public static string WhatsAppShareUrl(string link, string message = "", string to = "")
        {
            link = link ?? "";
            var marked = link.Contains("?") ? link + "&wa=1" : link + "?wa=1";
            var m = (message ?? "").Trim();
            var text = m.Length == 0 ? marked : m.Contains("{link}") ? ReplaceFirst(m, "{link}", marked) : m + "\n" + marked;
            var number = new string((to ?? "").Where(c => c >= '0' && c <= '9').ToArray()).TrimStart('0');
            return "https://wa.me/" + number + "?text=" + EncodeURIComponent(text);
        }

        static string ReplaceFirst(string s, string find, string with)
        {
            var i = s.IndexOf(find, StringComparison.Ordinal);
            return i < 0 ? s : s.Substring(0, i) + with + s.Substring(i + find.Length);
        }

        /// <summary>JavaScript's encodeURIComponent, so the address matches the other SDKs</summary>
        static string EncodeURIComponent(string s)
        {
            var b = new StringBuilder(Uri.EscapeDataString(s));
            foreach (var c in "!'()*") b.Replace("%" + ((int)c).ToString("X2"), c.ToString());
            return b.ToString();
        }
    }
}
