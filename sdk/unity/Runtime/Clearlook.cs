using System;
using System.Collections.Generic;
using UnityEngine;

namespace ClearlookSdk
{
    /// <summary>
    /// Clearlook for Unity: links that open the right place in your game, where installs came from,
    /// short links and invites, plus the events that go with them. The same API as every Clearlook SDK.
    /// <code>
    /// using ClearlookSdk;
    /// Clearlook.Init("pk_live_...", new ClearlookOptions { LinkDomains = new[] { "go.yourgame.com" } });
    /// var first = await ClearlookLinks.GetInitialLink(); if (first != null) Open(first.Path);
    /// var stop = ClearlookLinks.OnLink(link => Open(link.Path));
    /// </code>
    /// On Android and iOS the native SDKs do the work. In the Editor and on other platforms every call
    /// is a quiet no-op and the link calls answer null or Unavailable. Nothing here throws into the game.
    /// </summary>
    public static class Clearlook
    {
        public const string Version = "0.0.1";
        const string Wrapper = "unity/" + Version;

        static bool started;
        internal static INative Native { get; private set; }

        /// <summary>Starts Clearlook. Call it once, as the game starts (in Awake of your first scene). Later calls are ignored.</summary>
        public static void Init(string key, ClearlookOptions options = null)
        {
            try
            {
                if (started) return;
                started = true;
                MainThread.Capture();
                options = options ?? new ClearlookOptions();
                if (string.IsNullOrEmpty(key) || !(key.StartsWith("pk_live_") || key.StartsWith("pk_test_")))
                    Debug.LogWarning("Clearlook: the key should look like pk_live_... (the project key from the App page). Links will not resolve until it does.");
                Native = NativeBridge.Create();
                if (Native == null)
                {
                    ClearlookLinks.StartWithoutNative();
                    return;
                }
                var o = new Dictionary<string, object>
                {
                    ["host"] = options.Host ?? "",
                    ["crashes"] = options.Crashes,
                    ["contactTaps"] = options.ContactTaps,
                    ["kidsMode"] = options.KidsMode,
                    ["flushIntervalSec"] = options.FlushIntervalSec,
                    ["hangThresholdMs"] = options.HangThresholdMs,
                    ["linkDomains"] = options.LinkDomains ?? new string[0],
                    ["iosDeferral"] = options.IosDeferral,
                    ["wrapper"] = Wrapper,
                };
                if (options.Debug.HasValue) o["debug"] = options.Debug.Value;
                Native.Start(key ?? "", Json.Write(o));
                ClearlookLinks.Start(Native);
            }
            catch (Exception e)
            {
                Debug.LogWarning("Clearlook: Init ignored. " + e.Message);
            }
        }

        static void Do(string what, Action<INative> f)
        {
            try
            {
                if (Native != null) f(Native);
            }
            catch (Exception e)
            {
                Debug.LogWarning($"Clearlook: {what} ignored. {e.Message}");
            }
        }

        static string Props(IDictionary<string, object> props) => props == null ? null : Json.Write(props);

        public static void Track(string name, IDictionary<string, object> props = null) => Do("Track", n => n.Track(name, Props(props)));

        /// <summary>A scene or screen change: Unity draws in one view, so name them yourself.</summary>
        public static void Screen(string name, IDictionary<string, object> props = null) => Do("Screen", n => n.Screen(name, Props(props)));

        /// <summary>
        /// An AI assistant opened the game and the platform said so (an App Intent, Siri, an Android
        /// App Action). source: siri, chatgpt, claude, gemini, perplexity, copilot, google_assistant,
        /// alexa, meta_ai or other; action names what was asked for.
        /// </summary>
        public static void AssistantOpen(string source, string action = null, string path = null) => Do("AssistantOpen", n => n.AssistantOpen(source, action, path));

        public static void Identify(string userId) => Do("Identify", n => n.Identify(userId));

        /// <summary>
        /// The player, by your game's own id (never an email or phone number), after sign-up or
        /// log-in. It links analytics to them (hashed) and, when an invite link opened the game,
        /// records who invited them (the referral kit).
        /// </summary>
        public static void SetUserId(string userId) => Do("SetUserId", n => n.SetUserId(userId));

        public static void Reset() => Do("Reset", n => n.Reset());
        public static void SetConsent(bool analytics = true, bool replay = false, bool identify = false) => Do("SetConsent", n => n.SetConsent(analytics, replay, identify));
        public static void OptOut() => Do("OptOut", n => n.OptOut());
        public static void OptIn() => Do("OptIn", n => n.OptIn());

        public static bool IsOptedOut()
        {
            try { return Native != null && Native.IsOptedOut(); }
            catch (Exception) { return false; }
        }

        public static void AddBreadcrumb(string message, IDictionary<string, object> props = null) => Do("AddBreadcrumb", n => n.AddBreadcrumb(message, Props(props)));

        public static void Purchase(double amount, string currency, string productId) =>
            Track("$purchase", new Dictionary<string, object> { ["amount"] = amount, ["currency"] = currency, ["product_id"] = productId, ["store"] = "app" });

        public static void Flush() => Do("Flush", n => n.Flush());

        /// <summary>Call before Application.OpenURL for a contact link: the channel is kept, never the number.</summary>
        public static void ContactTapped(string url) => Do("ContactTapped", n => n.Contact(url));
    }
}
