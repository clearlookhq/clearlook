# Clearlook mobile SDK contract (shared by Android, iOS, Flutter, React Native)

Source of truth: the PRD "Clearlook for mobile apps" (claude.ai doc GRMsaS3fT7VS8sgeFr553f) and the
server in internal/mobile (mobile.go, crash.go). Events from Android and iOS must look identical.

## Wire
- POST {host}/api/mobile/v1/batch, gzip JSON `{"sent_at": RFC3339, "events": [...]}`, at most 100
  events and 500 KB compressed. Headers: X-Clearlook-Key (pk_...), X-Clearlook-App (package name /
  bundle id), X-Clearlook-Sdk (`android/1.0.0`, `ios/1.0.0`, `flutter/1.0.0+ios/1.0.0`).
  202 accepted | 400 drop batch | 401 stop sending 24 h | 403 app not allowed (stop 24 h) |
  413 split | 429 honour Retry-After | 5xx retry with backoff. `X-Clearlook-Disable: true` on any
  response: stop sending for 24 h.
- POST {host}/api/mobile/v1/crash, one report (same headers), body = the common event fields plus
  `type` (jvm|ndk|native|dart|js|oom|anr|hang|error), `handled`, `test`, `duration_ms`,
  `exceptions: [{type, value, frames: [{module, function, file, line, in_app, address}]}]`
  (innermost frame FIRST, each chain innermost first), `breadcrumbs: [{ts, category, message, data}]`
  (last 50), `free_memory_bucket`. iOS: also `image_uuid` / `image_addr` per frame when unsymbolicated.
- GET {host}/api/mobile/v1/config: `{flush_interval_sec, network_sample, replay:{...}, disabled}`, cache 24 h.
- Default host https://app.clearlook.dev; `host` option for self-hosted.

## Common fields on every event (set by the SDK)
event, ts (RFC3339 ms, UTC), event_id (UUIDv7), session_id (UUIDv7, new after 30 min in background),
install_id (random UUID, rotates every 24 h, never kept longer), install_day (YYYY-MM-DD, stored on
device), days_since_install, platform (android|ios), sdk, app_version, app_build, os (android|ios),
os_version, device_class (phone|tablet), ram_bucket (≤2GB|2-4|4-8|>8), model, locale, tz,
network (wifi|cellular|offline), screen (current), debug (bool), user_id (only after identify),
props (≤20 keys, key ≤64, strings ≤512, one level of nesting).

Reserved events: $install, $app_open {cold, start_ms}, $app_background {foreground_ms}, $app_update
{previous_version, previous_build}, $session_start, $session_end {duration_ms, screens}, $screen
{name, previous}, $contact {channel: whatsapp|phone|sms|email|telegram|messenger, screen}, $deep_link
{link_id, click_id, path, deferred, assistant (siri|chatgpt|claude|gemini|perplexity|copilot|
google_assistant|alexa|meta_ai|other), assistant_via (app_intent|siri_shortcut|app_action|handoff|
referrer), assistant_action (an intent's type name, ≤80)},
$crash, $error, $anr, $hang {duration_ms}, $network, $purchase, $identify.

Contact URL → channel: wa.me / api.whatsapp.com / whatsapp:// → whatsapp; tel: → phone; sms: /
smsto: → sms; mailto: → email; t.me / tg:// → telegram; m.me / fb-messenger:// → messenger.
Never send the number, address or text.

## Device queue and upload
Disk queue capped at 5 MB / 10,000 events, oldest dropped first. Flush every 30 s, at 50 events, and
when the app goes to background. Exponential backoff (2 s doubling to 10 min, with jitter). Crashes
are written to disk synchronously at crash time and sent on next launch. The SDK never crashes or
blocks the host app: every public entry point is wrapped, all work off the main thread.

## Public API (same names everywhere)
init/start(key, options), track(name, props), screen(name, props), identify(userId), reset(),
setConsent(analytics, replay, identify), optOut(), optIn(), isOptedOut(), captureError(error, props),
addBreadcrumb(message, props), purchase(amount, currency, productId), flush(), testCrash(),
handleLink(url), onDeepLink(callback), assistantOpen(source, action, path, via). Android: an opening
app's package (Activity.getReferrer) maps to an assistant; iOS: NSUserActivity.referrerURL's host. Options: host, autoScreens, crashes, contactTaps, kidsMode,
hashUserId, flushIntervalSec, maxQueueMb, debug, hangThresholdMs (iOS, default 2000).

## Flutter method channel `dev.clearlook/sdk`
Methods (arguments are maps): init {key, options, wrapper: "flutter/x.y.z"}, track {name, props},
screen {name, props}, identify {userId}, reset, setConsent {analytics, replay, identify}, optOut,
optIn, isOptedOut → bool, captureError {type: "dart", message, exceptionType, frames: [{module,
function, file, line, in_app}], fatal: bool, props}, addBreadcrumb {message, props}, flush,
testCrash, contact {url}, assistantOpen {source, action, path, via}. The native side tags events with sdk `flutter/x.y.z+android/a.b.c` or
`flutter/x.y.z+ios/a.b.c`.
