using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using UnityEngine;
using UnityEngine.Scripting;

namespace ClearlookSdk
{
    /// <summary>
    /// The native side, one per platform: the Clearlook Android SDK (through ClearlookUnity.java) or
    /// the Clearlook iOS SDK (through ClearlookUnity.swift). Everywhere else, and in the Editor, there
    /// is none. Answers are JSON text ("null" for none). Callbacks may come on any thread.
    /// </summary>
    internal interface INative
    {
        void Start(string key, string optionsJson);
        void Track(string name, string propsJson);
        void Screen(string name, string propsJson);
        void AssistantOpen(string source, string action, string path);
        void Identify(string userId);
        void SetUserId(string userId);
        void Reset();
        void SetConsent(bool analytics, bool replay, bool identify);
        void OptOut();
        void OptIn();
        bool IsOptedOut();
        void AddBreadcrumb(string message, string propsJson);
        void Flush();
        void Contact(string url);
        void OnLink(Action<string> cb);
        void HandleLink(string url, Action<string> cb);
        void GetInitialLink(Action<string> cb);
        void InstallResult(Action<string> cb);
        void CreateLink(string longLink, Action<string> cb);
        void InviteLink(string longLink, Action<string> cb);
        void QualifyReferral(string ev);
    }

    internal static class NativeBridge
    {
        /// <summary>The native side for this build, or null in the Editor and on other platforms.</summary>
        public static INative Create()
        {
#if UNITY_ANDROID && !UNITY_EDITOR
            return new AndroidNative();
#elif UNITY_IOS && !UNITY_EDITOR
            return new IosNative();
#else
            return null;
#endif
        }
    }

    /// <summary>Runs callbacks on Unity's main thread (the native SDKs answer on their own threads).</summary>
    internal static class MainThread
    {
        static SynchronizationContext context;

        /// <summary>Call from the main thread (Clearlook.Init does).</summary>
        public static void Capture()
        {
            if (context == null) context = SynchronizationContext.Current;
        }

        public static void Post(Action f)
        {
            void Run()
            {
                try { f(); }
                catch (Exception e) { Debug.LogWarning("Clearlook: a callback threw. " + e); }
            }
            if (context != null) context.Post(_ => Run(), null);
            else Run();
        }
    }

#if UNITY_ANDROID && !UNITY_EDITOR
    internal sealed class AndroidNative : INative
    {
        const string Bridge = "dev.clearlook.unity.ClearlookUnity";
        readonly AndroidJavaClass bridge;

        public AndroidNative()
        {
            try { bridge = new AndroidJavaClass(Bridge); }
            catch (Exception e) { Debug.LogWarning("Clearlook: the Android bridge is missing from the build. Reimport com.clearlook.links and build again. " + e.Message); }
        }

        /// <summary>The Java callback, as C#: Java calls onResult on its own thread.</summary>
        [Preserve]
        sealed class Callback : AndroidJavaProxy
        {
            readonly Action<string> f;
            public Callback(Action<string> f) : base(Bridge + "$Callback") { this.f = f; }
            [Preserve]
            public void onResult(string json)
            {
                try { f(json); }
                catch (Exception e) { Debug.LogWarning("Clearlook: " + e.Message); }
            }
        }

        // never null across JNI: Unity can't pick the method for a null argument, so "" stands for none
        static string S(string s) => s ?? "";

        void Call(string method, params object[] args)
        {
            try { bridge?.CallStatic(method, args); }
            catch (Exception e) { Debug.LogWarning($"Clearlook: {method} ignored. {e.Message}"); }
        }

        void Ask(string method, Action<string> cb, params object[] args)
        {
            try
            {
                if (bridge == null) { cb("null"); return; }
                var all = new object[args.Length + 1];
                Array.Copy(args, all, args.Length);
                all[args.Length] = new Callback(cb);
                bridge.CallStatic(method, all);
            }
            catch (Exception e)
            {
                Debug.LogWarning($"Clearlook: {method} answered empty. {e.Message}");
                cb("null");
            }
        }

        public void Start(string key, string optionsJson)
        {
            try
            {
                using (var player = new AndroidJavaClass("com.unity3d.player.UnityPlayer"))
                using (var activity = player.GetStatic<AndroidJavaObject>("currentActivity"))
                    Call("init", activity, S(key), S(optionsJson));
            }
            catch (Exception e) { Debug.LogWarning("Clearlook: Init ignored. " + e.Message); }
        }

        public void Track(string name, string propsJson) => Call("track", S(name), S(propsJson));
        public void Screen(string name, string propsJson) => Call("screen", S(name), S(propsJson));
        public void AssistantOpen(string source, string action, string path) => Call("assistantOpen", S(source), S(action), S(path));
        public void Identify(string userId) => Call("identify", S(userId));
        public void SetUserId(string userId) => Call("setUserId", S(userId));
        public void Reset() => Call("reset");
        public void SetConsent(bool analytics, bool replay, bool identify) => Call("setConsent", analytics, replay, identify);
        public void OptOut() => Call("optOut");
        public void OptIn() => Call("optIn");

        public bool IsOptedOut()
        {
            try { return bridge != null && bridge.CallStatic<bool>("isOptedOut"); }
            catch (Exception) { return false; }
        }

        public void AddBreadcrumb(string message, string propsJson) => Call("addBreadcrumb", S(message), S(propsJson));
        public void Flush() => Call("flush");
        public void Contact(string url) => Call("contact", S(url));
        public void OnLink(Action<string> cb) => Ask("onLink", cb);
        public void HandleLink(string url, Action<string> cb) => Ask("handleLink", cb, S(url));
        public void GetInitialLink(Action<string> cb) => Ask("getInitialLink", cb);
        public void InstallResult(Action<string> cb) => Ask("installResult", cb);
        public void CreateLink(string longLink, Action<string> cb) => Ask("createLink", cb, S(longLink));
        public void InviteLink(string longLink, Action<string> cb) => Ask("inviteLink", cb, S(longLink));
        public void QualifyReferral(string ev) => Call("qualifyReferral", S(ev));
    }
#endif

#if UNITY_IOS && !UNITY_EDITOR
    internal sealed class IosNative : INative
    {
        delegate void NativeCallback(int id, IntPtr json);

        [DllImport("__Internal")] static extern void clearlook_start(byte[] key, byte[] optionsJson);
        [DllImport("__Internal")] static extern void clearlook_track(byte[] name, byte[] propsJson);
        [DllImport("__Internal")] static extern void clearlook_screen(byte[] name, byte[] propsJson);
        [DllImport("__Internal")] static extern void clearlook_assistant_open(byte[] source, byte[] action, byte[] path);
        [DllImport("__Internal")] static extern void clearlook_identify(byte[] userId);
        [DllImport("__Internal")] static extern void clearlook_set_user_id(byte[] userId);
        [DllImport("__Internal")] static extern void clearlook_reset();
        [DllImport("__Internal")] static extern void clearlook_set_consent([MarshalAs(UnmanagedType.U1)] bool analytics, [MarshalAs(UnmanagedType.U1)] bool replay, [MarshalAs(UnmanagedType.U1)] bool identify);
        [DllImport("__Internal")] static extern void clearlook_opt_out();
        [DllImport("__Internal")] static extern void clearlook_opt_in();
        [DllImport("__Internal")] [return: MarshalAs(UnmanagedType.U1)] static extern bool clearlook_is_opted_out();
        [DllImport("__Internal")] static extern void clearlook_add_breadcrumb(byte[] message, byte[] propsJson);
        [DllImport("__Internal")] static extern void clearlook_flush();
        [DllImport("__Internal")] static extern void clearlook_contact(byte[] url);
        [DllImport("__Internal")] static extern void clearlook_on_link(NativeCallback cb);
        [DllImport("__Internal")] static extern void clearlook_handle_link(int id, byte[] url, NativeCallback cb);
        [DllImport("__Internal")] static extern void clearlook_get_initial_link(int id, NativeCallback cb);
        [DllImport("__Internal")] static extern void clearlook_install_result(int id, NativeCallback cb);
        [DllImport("__Internal")] static extern void clearlook_create_link(int id, byte[] longLink, NativeCallback cb);
        [DllImport("__Internal")] static extern void clearlook_invite_link(int id, byte[] longLink, NativeCallback cb);
        [DllImport("__Internal")] static extern void clearlook_qualify_referral(byte[] ev);

        static readonly object gate = new object();
        static readonly Dictionary<int, Action<string>> waiting = new Dictionary<int, Action<string>>();
        static Action<string> onLink;
        static int next = 1;
        // kept for the life of the game, so the function pointer the Swift side holds stays valid
        static readonly NativeCallback answer = Answer;

        /// <summary>UTF-8 with its terminating zero; null stays null</summary>
        static byte[] U(string s) => s == null ? null : Encoding.UTF8.GetBytes(s + "\0");

        static string FromUtf8(IntPtr p)
        {
            if (p == IntPtr.Zero) return "null";
            int n = 0;
            while (Marshal.ReadByte(p, n) != 0) n++;
            var bytes = new byte[n];
            Marshal.Copy(p, bytes, 0, n);
            return Encoding.UTF8.GetString(bytes);
        }

        [AOT.MonoPInvokeCallback(typeof(NativeCallback))]
        static void Answer(int id, IntPtr json)
        {
            try
            {
                var s = FromUtf8(json);
                Action<string> f;
                lock (gate)
                {
                    if (id == 0) f = onLink;
                    else if (waiting.TryGetValue(id, out f)) waiting.Remove(id);
                }
                f?.Invoke(s);
            }
            catch (Exception e) { Debug.LogWarning("Clearlook: " + e.Message); }
        }

        static int Wait(Action<string> cb)
        {
            lock (gate)
            {
                int id = next++;
                if (next == int.MaxValue) next = 1;
                waiting[id] = cb;
                return id;
            }
        }

        static void Safe(string what, Action f)
        {
            try { f(); }
            catch (Exception e) { Debug.LogWarning($"Clearlook: {what} ignored. {e.Message}"); }
        }

        static void Ask(string what, Action<string> cb, Action<int> f)
        {
            int id = Wait(cb);
            try { f(id); }
            catch (Exception e)
            {
                lock (gate) waiting.Remove(id);
                Debug.LogWarning($"Clearlook: {what} answered empty. {e.Message}");
                cb("null");
            }
        }

        public void Start(string key, string optionsJson) => Safe("Init", () => clearlook_start(U(key), U(optionsJson)));
        public void Track(string name, string propsJson) => Safe("Track", () => clearlook_track(U(name), U(propsJson)));
        public void Screen(string name, string propsJson) => Safe("Screen", () => clearlook_screen(U(name), U(propsJson)));
        public void AssistantOpen(string source, string action, string path) => Safe("AssistantOpen", () => clearlook_assistant_open(U(source), U(action), U(path)));
        public void Identify(string userId) => Safe("Identify", () => clearlook_identify(U(userId)));
        public void SetUserId(string userId) => Safe("SetUserId", () => clearlook_set_user_id(U(userId)));
        public void Reset() => Safe("Reset", clearlook_reset);
        public void SetConsent(bool analytics, bool replay, bool identify) => Safe("SetConsent", () => clearlook_set_consent(analytics, replay, identify));
        public void OptOut() => Safe("OptOut", clearlook_opt_out);
        public void OptIn() => Safe("OptIn", clearlook_opt_in);

        public bool IsOptedOut()
        {
            try { return clearlook_is_opted_out(); }
            catch (Exception) { return false; }
        }

        public void AddBreadcrumb(string message, string propsJson) => Safe("AddBreadcrumb", () => clearlook_add_breadcrumb(U(message), U(propsJson)));
        public void Flush() => Safe("Flush", clearlook_flush);
        public void Contact(string url) => Safe("ContactTapped", () => clearlook_contact(U(url)));

        public void OnLink(Action<string> cb)
        {
            lock (gate) onLink = cb;
            Safe("OnLink", () => clearlook_on_link(answer));
        }

        public void HandleLink(string url, Action<string> cb) => Ask("HandleLink", cb, id => clearlook_handle_link(id, U(url), answer));
        public void GetInitialLink(Action<string> cb) => Ask("GetInitialLink", cb, id => clearlook_get_initial_link(id, answer));
        public void InstallResult(Action<string> cb) => Ask("GetInstallResult", cb, id => clearlook_install_result(id, answer));
        public void CreateLink(string longLink, Action<string> cb) => Ask("CreateLink", cb, id => clearlook_create_link(id, U(longLink), answer));
        public void InviteLink(string longLink, Action<string> cb) => Ask("CreateInviteLink", cb, id => clearlook_invite_link(id, U(longLink), answer));
        public void QualifyReferral(string ev) => Safe("QualifyReferral", () => clearlook_qualify_referral(U(ev)));
    }
#endif
}
