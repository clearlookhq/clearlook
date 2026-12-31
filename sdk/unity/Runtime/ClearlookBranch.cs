using System;
using System.Collections.Generic;
using UnityEngine;

namespace ClearlookSdk
{
    /// <summary>
    /// For games moving from Branch: the same callback shape as Branch.initSession, with Branch's keys
    /// (+clicked_branch_link, +is_first_session, $deeplink_path, ~campaign, ~channel, ~feature) and
    /// every query parameter of the link's page, so the code that reads them can stay as it is.
    /// </summary>
    public static partial class ClearlookLinks
    {
        /// <summary>
        /// Calls back with the link that opened the game (or that it was installed from), then with
        /// every link after, on the main thread. Error is always null. Returns the way to stop.
        /// </summary>
        public static Action BranchSubscribe(Action<Dictionary<string, object>, string> callback)
        {
            if (callback == null) return () => { };
            string firstKey = null;
            var stopped = false;
            void Give(ClearlookLink l)
            {
                try { callback(BranchParams(l), null); }
                catch (Exception e) { Debug.LogWarning("Clearlook: a BranchSubscribe callback threw. " + e); }
            }
            var stop = OnLink(l =>
            {
                if (Key(l) == firstKey) { firstKey = null; return; } // the first link, already given
                Give(l);
            });
            GetInitialLink().ContinueWith(t =>
            {
                if (t.Status != System.Threading.Tasks.TaskStatus.RanToCompletion || t.Result == null) return;
                var l = t.Result;
                MainThread.Post(() =>
                {
                    if (stopped) return;
                    firstKey = Key(l);
                    Give(l);
                });
            });
            return () => { stopped = true; stop(); };
        }

        /// <summary>Branch's keys for a Clearlook link, like Branch.getLatestReferringParams.</summary>
        public static Dictionary<string, object> BranchParams(ClearlookLink l)
        {
            var m = new Dictionary<string, object>();
            if (l == null) { m["+clicked_branch_link"] = false; return m; }
            var url = l.Url ?? "";
            var hash = url.IndexOf('#');
            if (hash >= 0) url = url.Substring(0, hash);
            var qi = url.IndexOf('?');
            if (qi >= 0)
                foreach (var part in url.Substring(qi + 1).Split('&'))
                {
                    if (part.Length == 0) continue;
                    var eq = part.IndexOf('=');
                    m[Dec(eq < 0 ? part : part.Substring(0, eq))] = eq < 0 ? "" : Dec(part.Substring(eq + 1));
                }
            var path = qi >= 0 ? url.Substring(0, qi) : url;
            var scheme = path.IndexOf("://", StringComparison.Ordinal);
            if (scheme >= 0)
            {
                var slash = path.IndexOf('/', scheme + 3);
                path = slash < 0 ? "" : path.Substring(slash);
            }
            if (path.Length == 0) path = (l.Path ?? "/").Split('?')[0];
            m["+clicked_branch_link"] = true;
            m["+is_first_session"] = l.Deferred;
            m["$deeplink_path"] = path.TrimStart('/');
            m["$canonical_url"] = l.Url ?? "";
            m["~id"] = l.LinkId ?? "";
            var c = !string.IsNullOrEmpty(l.Campaign) ? l.Campaign : Utm(l, "campaign");
            if (c.Length > 0) m["~campaign"] = c;
            if (Utm(l, "source").Length > 0) m["~channel"] = Utm(l, "source");
            if (Utm(l, "medium").Length > 0) m["~feature"] = Utm(l, "medium");
            return m;
        }

        static string Key(ClearlookLink l) => l.LinkId + "|" + l.Path + "|" + l.Deferred;
        static string Utm(ClearlookLink l, string k) => l.Utm != null && l.Utm.TryGetValue(k, out var v) && v != null ? v : "";
        static string Dec(string s)
        {
            try { return Uri.UnescapeDataString(s.Replace('+', ' ')); }
            catch (Exception) { return s; }
        }
    }
}
