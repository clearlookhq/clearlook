package dev.clearlook.unity;

import android.content.Context;
import android.util.Log;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.Iterator;
import java.util.List;
import java.util.Map;

import dev.clearlook.Clearlook;
import dev.clearlook.ClearlookLink;
import dev.clearlook.ClearlookLinks;
import dev.clearlook.ClearlookOptions;
import dev.clearlook.InstallResult;
import kotlin.Unit;

/**
 * com.clearlook.links on Android: the C# API onto the Clearlook Android SDK (dev.clearlook:android,
 * added to the Gradle build by the package's editor script). Values cross as JSON text, and every
 * method catches what it throws: nothing here can crash the game.
 */
public final class ClearlookUnity {
    private static final String TAG = "Clearlook";

    /** C# implements this with an AndroidJavaProxy; json is "null" when there's nothing to give */
    public interface Callback {
        void onResult(String json);
    }

    private ClearlookUnity() {}

    private static void give(Callback cb, String json) {
        if (cb == null) return;
        try {
            cb.onResult(json);
        } catch (Throwable t) {
            Log.w(TAG, "a Unity callback threw", t);
        }
    }

    public static void init(Context context, String key, String optionsJson) {
        try {
            if (key == null || key.trim().isEmpty()) {
                Log.w(TAG, "Init: the project key is empty. Pass the key from the App page: Clearlook.Init(\"pk_live_...\")");
                return;
            }
            JSONObject o = optionsJson == null ? new JSONObject() : new JSONObject(optionsJson);
            String host = o.optString("host", "");
            String wrapper = o.optString("wrapper", "");
            List<String> domains = new ArrayList<>();
            JSONArray d = o.optJSONArray("linkDomains");
            if (d != null) for (int i = 0; i < d.length(); i++) {
                String s = d.optString(i, "");
                if (!s.trim().isEmpty()) domains.add(s.trim());
            }
            Boolean debug = o.has("debug") && !o.isNull("debug") ? o.optBoolean("debug") : null;
            ClearlookOptions options = new ClearlookOptions(
                    host.isEmpty() ? "https://app.clearlook.dev" : host,
                    false, // a game draws in one Activity: Clearlook.Screen names the scenes
                    o.optBoolean("crashes", true),
                    o.optBoolean("contactTaps", true),
                    5_000L,
                    o.optBoolean("kidsMode", false),
                    o.optInt("flushIntervalSec", 30),
                    debug,
                    wrapper.isEmpty() ? null : wrapper,
                    domains);
            Clearlook.init(context, key.trim(), options);
        } catch (Throwable t) {
            Log.w(TAG, "Init ignored", t);
        }
    }

    public static void track(String name, String propsJson) {
        try { Clearlook.track(name, map(propsJson)); } catch (Throwable t) { Log.w(TAG, "Track ignored", t); }
    }

    public static void screen(String name, String propsJson) {
        try { Clearlook.screen(name, map(propsJson)); } catch (Throwable t) { Log.w(TAG, "Screen ignored", t); }
    }

    public static void assistantOpen(String source, String action, String path) {
        try { Clearlook.assistantOpen(source, emptyToNull(action), emptyToNull(path), "app_action"); } catch (Throwable t) { Log.w(TAG, "AssistantOpen ignored", t); }
    }

    public static void identify(String userId) {
        try { Clearlook.identify(userId); } catch (Throwable t) { Log.w(TAG, "Identify ignored", t); }
    }

    public static void setUserId(String userId) {
        try { Clearlook.setUserId(userId); } catch (Throwable t) { Log.w(TAG, "SetUserId ignored", t); }
    }

    public static void reset() {
        try { Clearlook.reset(); } catch (Throwable t) { Log.w(TAG, "Reset ignored", t); }
    }

    public static void setConsent(boolean analytics, boolean replay, boolean identify) {
        try { Clearlook.setConsent(analytics, replay, identify); } catch (Throwable t) { Log.w(TAG, "SetConsent ignored", t); }
    }

    public static void optOut() {
        try { Clearlook.optOut(); } catch (Throwable t) { Log.w(TAG, "OptOut ignored", t); }
    }

    public static void optIn() {
        try { Clearlook.optIn(); } catch (Throwable t) { Log.w(TAG, "OptIn ignored", t); }
    }

    public static boolean isOptedOut() {
        try { return Clearlook.isOptedOut(); } catch (Throwable t) { return false; }
    }

    public static void addBreadcrumb(String message, String propsJson) {
        try { Clearlook.addBreadcrumb(message, map(propsJson)); } catch (Throwable t) { Log.w(TAG, "AddBreadcrumb ignored", t); }
    }

    public static void flush() {
        try { Clearlook.flush(); } catch (Throwable t) { Log.w(TAG, "Flush ignored", t); }
    }

    public static void contact(String url) {
        try { Clearlook.contactTapped(url); } catch (Throwable t) { Log.w(TAG, "ContactTapped ignored", t); }
    }

    /* ── links (Deep Links PRD DL-10) ── */

    /** every link the SDK resolves, from now on (the opening one, later ones, an install's link) */
    public static void onLink(final Callback cb) {
        try {
            ClearlookLinks.onLink(l -> { give(cb, linkJson(l).toString()); return Unit.INSTANCE; });
        } catch (Throwable t) {
            Log.w(TAG, "OnLink ignored", t);
        }
    }

    /** a link Unity handed over (Application.absoluteURL, deepLinkActivated); the SDK records it once */
    public static void handleLink(String url, final Callback cb) {
        try {
            ClearlookLinks.handle(url, l -> { give(cb, l == null ? "null" : linkJson(l).toString()); return Unit.INSTANCE; });
        } catch (Throwable t) {
            give(cb, "null");
        }
    }

    public static void getInitialLink(final Callback cb) {
        try {
            ClearlookLinks.getInitialLink(l -> { give(cb, l == null ? "null" : linkJson(l).toString()); return Unit.INSTANCE; });
        } catch (Throwable t) {
            give(cb, "null");
        }
    }

    /** DL-24: where this install came from */
    public static void installResult(final Callback cb) {
        try {
            ClearlookLinks.getInstallResult(r -> { give(cb, installJson(r)); return Unit.INSTANCE; });
        } catch (Throwable t) {
            give(cb, "null");
        }
    }

    public static void createLink(final String longLink, final Callback cb) {
        try {
            ClearlookLinks.shorten(longLink, s -> { give(cb, JSONObject.quote(s)); return Unit.INSTANCE; });
        } catch (Throwable t) {
            give(cb, JSONObject.quote(longLink));
        }
    }

    /** DL-21, the referral kit */
    public static void inviteLink(String longLink, final Callback cb) {
        try {
            ClearlookLinks.invite(longLink, s -> { give(cb, s == null ? "null" : JSONObject.quote(s)); return Unit.INSTANCE; });
        } catch (Throwable t) {
            give(cb, "null");
        }
    }

    public static void qualifyReferral(String event) {
        try { ClearlookLinks.qualifyReferral(event == null || event.isEmpty() ? "signup" : event); } catch (Throwable t) { Log.w(TAG, "QualifyReferral ignored", t); }
    }

    /* ── shapes ── */

    private static JSONObject linkJson(ClearlookLink l) {
        JSONObject o = new JSONObject();
        try {
            o.put("url", l.getUrl());
            o.put("path", l.getPath());
            o.put("linkId", l.getLinkId());
            o.put("utm", new JSONObject(l.getUtm()));
            o.put("campaign", l.getCampaign());
            o.put("deferred", l.getDeferred());
        } catch (Throwable ignored) {
        }
        return o;
    }

    private static String installJson(InstallResult r) {
        JSONObject o = new JSONObject();
        try {
            if (r instanceof InstallResult.Attributed) {
                o.put("status", "attributed");
                o.put("link", linkJson(((InstallResult.Attributed) r).getLink()));
            } else if (r instanceof InstallResult.Unavailable) {
                o.put("status", "unavailable");
                o.put("reason", ((InstallResult.Unavailable) r).getReason());
                o.put("message", ((InstallResult.Unavailable) r).getMessage());
            } else {
                o.put("status", "organic");
            }
        } catch (Throwable ignored) {
        }
        return o.toString();
    }

    private static String emptyToNull(String s) {
        return s == null || s.isEmpty() ? null : s;
    }

    private static Map<String, Object> map(String json) {
        if (json == null || json.isEmpty() || json.equals("null")) return null;
        try {
            return toMap(new JSONObject(json));
        } catch (Throwable t) {
            return null;
        }
    }

    private static Map<String, Object> toMap(JSONObject o) {
        Map<String, Object> m = new HashMap<>();
        Iterator<String> keys = o.keys();
        while (keys.hasNext()) {
            String k = keys.next();
            m.put(k, plain(o.opt(k)));
        }
        return m;
    }

    private static Object plain(Object v) {
        if (v == null || v == JSONObject.NULL) return null;
        if (v instanceof JSONObject) return toMap((JSONObject) v);
        if (v instanceof JSONArray) {
            JSONArray a = (JSONArray) v;
            List<Object> out = new ArrayList<>();
            for (int i = 0; i < a.length(); i++) out.add(plain(a.opt(i)));
            return out;
        }
        return v;
    }
}
