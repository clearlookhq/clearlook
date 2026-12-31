/// Clearlook for Flutter: who uses your app, where it breaks, and who taps to contact you.
///
/// ```dart
/// void main() async {
///   WidgetsFlutterBinding.ensureInitialized();
///   await Clearlook.init('pk_live_...');
///   runApp(MaterialApp(navigatorObservers: [ClearlookObserver()], home: Home()));
/// }
/// ```
///
/// No advertising ID and no device ID: a random install id that changes every day. Every call is
/// safe to make before init, and none of them can throw into your app.
library clearlook;

import 'dart:async';
import 'dart:convert';
import 'dart:io' show ContentType, HttpClient, Platform;

import 'package:app_links/app_links.dart';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';

import 'src/stack.dart';

export 'src/stack.dart' show parseStack;

const String clearlookFlutterVersion = '0.0.3';

class ClearlookOptions {
  const ClearlookOptions({
    this.host,
    this.autoScreens = true,
    this.crashes = true,
    this.contactTaps = true,
    this.kidsMode = false,
    this.flushIntervalSec = 30,
    this.debug,
    this.hangThresholdMs = 2000,
    this.appPackage,
    this.linkDomains = const [],
    this.iosDeferral = false,
  });

  /// Your own server when you self-host.
  final String? host;
  final bool autoScreens;
  final bool crashes;
  final bool contactTaps;
  final bool kidsMode;
  final int flushIntervalSec;

  /// null: debug builds count as debug (kept out of the real numbers).
  final bool? debug;

  /// iOS only: a hang is the main thread blocked this long.
  final int hangThresholdMs;

  /// Your Dart package name, to mark which stack frames are your code (pubspec "name").
  final String? appPackage;

  /// Your Clearlook link domains (go.yourapp.com). Empty asks the server about any https link
  /// that opens the app.
  final List<String> linkDomains;

  /// iPhone installs from a link (off by default). When on, and turned on for the app in Clearlook,
  /// the app's first launch looks once for the link the person copied on the link's page. iOS may
  /// ask them to allow the paste; if they don't, the app just opens as usual.
  final bool iosDeferral;

  Map<String, Object?> toMap() => {
        if (host != null) 'host': host,
        'autoScreens': autoScreens,
        'crashes': crashes,
        'contactTaps': contactTaps,
        'kidsMode': kidsMode,
        'flushIntervalSec': flushIntervalSec,
        if (debug != null) 'debug': debug,
        'hangThresholdMs': hangThresholdMs,
        'linkDomains': linkDomains,
      };
}

/// A Clearlook link that opened the app: right away, or on the first launch after the person
/// installed the app from it ([deferred]).
class ClearlookLink {
  const ClearlookLink({required this.url, required this.path, required this.linkId, this.utm = const {}, this.campaign = '', this.deferred = false});

  /// The page the link points to, like https://shop.example/product/42.
  final String url;

  /// Its path and query, ready for a router: /product/42.
  final String path;
  final String linkId;

  /// The link's tags: source, medium, campaign.
  final Map<String, String> utm;
  final String campaign;

  /// True when the app was installed from this link and is opening for the first time.
  final bool deferred;

  static ClearlookLink? fromMap(Object? m) {
    if (m is! Map) return null;
    final id = m['linkId'];
    if (id is! String || id.isEmpty) return null;
    final utm = <String, String>{};
    final u = m['utm'];
    if (u is Map) u.forEach((k, v) => utm['$k'] = '$v');
    return ClearlookLink(
      url: '${m['url'] ?? ''}',
      path: '${m['path'] ?? '/'}',
      linkId: id,
      utm: utm,
      campaign: '${m['campaign'] ?? ''}',
      deferred: m['deferred'] == true,
    );
  }

  /// [url] as a Uri, the shape firebase_dynamic_links gave (PendingDynamicLinkData.link), so a
  /// handler moved from Firebase keeps working as it is.
  Uri get link => Uri.tryParse(url) ?? Uri();

  /// [utm] keyed as firebase_dynamic_links had them: utm_source, utm_medium, utm_campaign.
  Map<String, String> get utmParameters => {for (final e in utm.entries) 'utm_${e.key}': e.value};

  /// The link the way Branch's session data had it, for handlers moved from flutter_branch_sdk:
  /// +clicked_branch_link, +is_first_session, \$deeplink_path, \$canonical_url, ~campaign,
  /// ~channel (the source), ~feature (the medium), ~id, and every query parameter of [url] (where a
  /// Branch link's own data lives after the import).
  Map<String, Object?> get branchParams {
    final u = Uri.tryParse(url);
    final m = <String, Object?>{};
    u?.queryParameters.forEach((k, v) => m[k] = v);
    final p = u?.path ?? path;
    m['+clicked_branch_link'] = true;
    m['+is_first_session'] = deferred;
    m['\$deeplink_path'] = p.startsWith('/') ? p.substring(1) : p;
    m['\$canonical_url'] = url;
    m['~id'] = linkId;
    final c = campaign.isNotEmpty ? campaign : (utm['campaign'] ?? '');
    if (c.isNotEmpty) m['~campaign'] = c;
    if ((utm['source'] ?? '').isNotEmpty) m['~channel'] = utm['source'];
    if ((utm['medium'] ?? '').isNotEmpty) m['~feature'] = utm['medium'];
    return m;
  }

  @override
  String toString() => 'ClearlookLink($path, $linkId${deferred ? ', deferred' : ''})';
}

/// Where this install came from (Deep Links PRD DL-24), decided once on the first launch and the
/// same answer after. [ClearlookLinks.getInstallResult] never throws.
///
/// ```dart
/// switch (await ClearlookLinks.instance.getInstallResult()) {
///   case InstallAttributed(:final link): router.go(link.path);
///   case InstallOrganic(): showWelcome();
///   case InstallUnavailable(:final reason, :final message): debugPrint('$reason: $message');
/// }
/// ```
sealed class InstallResult {
  const InstallResult();

  static InstallResult fromMap(Object? m) {
    if (m is Map) {
      switch (m['status']) {
        case 'attributed':
          final l = ClearlookLink.fromMap(m['link']);
          if (l != null) return InstallAttributed(l);
        case 'organic':
          return const InstallOrganic();
        case 'unavailable':
          return InstallUnavailable('${m['reason'] ?? 'network'}', '${m['message'] ?? ''}');
      }
    }
    return const InstallUnavailable('not_started', 'Clearlook.init hasn\'t run yet, or this platform has no Clearlook SDK. Call it in main(), then ask again.');
  }
}

/// Installed from a Clearlook link.
final class InstallAttributed extends InstallResult {
  const InstallAttributed(this.link);
  final ClearlookLink link;
  @override
  String toString() => 'InstallAttributed($link)';
}

/// Installed from the store with no link.
final class InstallOrganic extends InstallResult {
  const InstallOrganic();
  @override
  String toString() => 'InstallOrganic()';
}

/// Not known: [reason] is `simulator`, `no_play_services`, `not_play_install`, `ios_deferral_off`,
/// `network`, `not_first_launch` or `not_started`; [message] says it in words, with what to do.
final class InstallUnavailable extends InstallResult {
  const InstallUnavailable(this.reason, this.message);
  final String reason;
  final String message;
  @override
  String toString() => 'InstallUnavailable($reason: $message)';
}

class Clearlook {
  Clearlook._();

  static void Function(ClearlookLink link)? _onLink;
  static ClearlookLink? _waiting;

  @visibleForTesting
  static const MethodChannel channel = MethodChannel('dev.clearlook/sdk');

  static bool _started = false;
  static String? _appPackage;

  /// Starts Clearlook. Safe to call once; later calls are ignored.
  static Future<void> init(String key, [ClearlookOptions options = const ClearlookOptions()]) async {
    if (_started) return;
    _started = true;
    _appPackage = options.appPackage;
    channel.setMethodCallHandler(_fromNative);
    ClearlookLinks.instance._start(key, options);
    await _call('init', {'key': key, 'options': options.toMap(), 'wrapper': 'flutter/$clearlookFlutterVersion'});
    if (options.crashes) _hookErrors();
  }

  static Future<void> track(String name, [Map<String, Object?>? props]) => _call('track', {'name': name, 'props': props});

  /// A screen, when the navigator observer can't see it (tabs, sheets, custom routers).
  static Future<void> screen(String name, [Map<String, Object?>? props]) => _call('screen', {'name': name, 'props': props});

  /// An AI assistant opened the app and the platform said so: call it from an App Intent (Siri,
  /// Shortcuts, Apple Intelligence) or an Android App Action. [source] is siri, chatgpt, claude,
  /// gemini, perplexity, copilot, google_assistant, alexa, meta_ai or other; [action] names what
  /// was asked for. Counted as an open from that assistant; the person's words are never sent.
  /// Links the assistant sent are counted without this.
  static Future<void> assistantOpen(String source, {String? action, String? path, String? via}) =>
      _call('assistantOpen', {'source': source, 'action': action, 'path': path, 'via': via ?? (!kIsWeb && Platform.isIOS ? 'app_intent' : 'app_action')});

  /// Link events to your own user id after login. Off unless you call it.
  static Future<void> identify(String userId) => _call('identify', {'userId': userId});

  static Future<void> reset() => _call('reset');

  /// The person using the app, by your app's own id (never an email or phone number), after
  /// sign-up or log-in. It links analytics to them (as [identify] does, hashed) and, when an
  /// invite link opened the app, records who invited them (the referral kit).
  static Future<void> setUserId(String userId) => _call('setUserId', {'userId': userId});

  static Future<void> setConsent({bool analytics = true, bool replay = false, bool identify = false}) =>
      _call('setConsent', {'analytics': analytics, 'replay': replay, 'identify': identify});

  static Future<void> optOut() => _call('optOut');
  static Future<void> optIn() => _call('optIn');

  static Future<bool> isOptedOut() async {
    try {
      return await channel.invokeMethod<bool>('isOptedOut') ?? false;
    } catch (_) {
      return false;
    }
  }

  /// A handled error, with its stack.
  static Future<void> captureError(Object error, [StackTrace? stack, Map<String, Object?>? props]) =>
      _error(error, stack ?? StackTrace.current, fatal: false, props: props);

  static Future<void> addBreadcrumb(String message, [Map<String, Object?>? props]) =>
      _call('addBreadcrumb', {'message': message, 'props': props});

  static Future<void> purchase(double amount, String currency, String productId) =>
      _call('track', {'name': r'$purchase', 'props': {'amount': amount, 'currency': currency, 'product_id': productId, 'store': 'app'}});

  static Future<void> flush() => _call('flush');

  /// A deliberate native crash, to check setup. Works in debug builds only.
  static Future<void> testCrash() => _call('testCrash');

  /// Call before opening a contact link (wa.me, tel:, sms:, mailto:, t.me, m.me):
  /// Clearlook records the channel and the screen, never the number, address or text.
  static Future<void> contactTapped(String url) => _call('contact', {'url': url});

  /// Clearlook links that open the app: right away, or after the person installed the app from
  /// one. A link that arrives before this is set waits for it.
  ///
  /// ```dart
  /// Clearlook.onLink((link) => router.go(link.path));
  /// ```
  static void onLink(void Function(ClearlookLink link) handler) {
    _onLink = handler;
    final w = _waiting;
    if (w != null) {
      _waiting = null;
      handler(w);
    }
  }

  static Future<dynamic> _fromNative(MethodCall call) async {
    if (call.method != 'link') return null;
    final link = ClearlookLink.fromMap(call.arguments);
    if (link == null) return null;
    _deliver(link);
    return null;
  }

  static void _deliver(ClearlookLink link) {
    // DL-24: the same link twice within 2 seconds (a router and the SDK both firing) goes to the app once
    if (!ClearlookLinks.instance._firstTime(link)) return;
    ClearlookLinks.instance._add(link);
    final h = _onLink;
    if (h == null) {
      _waiting = link;
    } else {
      try {
        h(link);
      } catch (e, s) {
        _error(e, s, fatal: false);
      }
    }
  }

  @visibleForTesting
  static Future<dynamic> deliverForTest(MethodCall call) => _fromNative(call);

  static Future<void> _call(String method, [Map<String, Object?>? args]) async {
    try {
      await channel.invokeMethod<void>(method, args);
    } catch (e) {
      if (kDebugMode) debugPrint('Clearlook: $method ignored ($e)');
    }
  }

  static Future<void> _error(Object error, StackTrace stack, {required bool fatal, Map<String, Object?>? props}) {
    final type = error is Error || error is Exception ? error.runtimeType.toString() : 'Error';
    return _call('captureError', {
      'type': 'dart',
      'exceptionType': type,
      'message': error.toString(),
      'frames': parseStack(stack, appPackage: _appPackage),
      'fatal': fatal,
      'props': props,
    });
  }

  static void _hookErrors() {
    final previous = FlutterError.onError;
    FlutterError.onError = (details) {
      _error(details.exception, details.stack ?? StackTrace.empty, fatal: !details.silent);
      previous?.call(details);
    };
    final platform = PlatformDispatcher.instance.onError;
    PlatformDispatcher.instance.onError = (error, stack) {
      _error(error, stack, fatal: true);
      return platform?.call(error, stack) ?? false;
    };
  }

  /// Runs [body] in a zone whose uncaught errors Clearlook reports (for older apps that don't use
  /// PlatformDispatcher.onError).
  static R? runGuarded<R>(R Function() body) =>
      runZonedGuarded(body, (e, s) => _error(e, s, fatal: true));
}

/// Clearlook links in the shape Firebase Dynamic Links had, so moving over is a rename:
///
/// ```dart
/// final first = await ClearlookLinks.instance.getInitialLink();
/// if (first != null) router.go(first.path);
/// ClearlookLinks.instance.onLink.listen((link) => router.go(link.path));
/// ```
///
/// Android reads links (and Google Play's install referrer) natively; iPhone links come through
/// app_links. Firebase Auth links (/__/auth/) are never touched, and nothing here throws.
class ClearlookLinks {
  ClearlookLinks._();
  static final ClearlookLinks instance = ClearlookLinks._();

  /// How long after start a link still counts as the one that opened the app. On Android the
  /// install referrer can take a few seconds on the first launch.
  static const Duration launchWindow = Duration(seconds: 6);

  final StreamController<ClearlookLink> _links = StreamController<ClearlookLink>.broadcast();
  final Completer<ClearlookLink?> _first = Completer<ClearlookLink?>();
  String _key = '';
  String _host = 'https://app.clearlook.dev';
  List<String> _domains = const [];
  bool _started = false;
  Uri? _lastUri;
  DateTime _lastAt = DateTime.fromMillisecondsSinceEpoch(0);
  String? _lastKey;
  DateTime _lastKeyAt = DateTime.fromMillisecondsSinceEpoch(0);

  /// for tests: what "now" is
  @visibleForTesting
  DateTime Function() clock = DateTime.now;

  /// The same link again within 2 seconds is not a new open.
  bool _firstTime(ClearlookLink l) {
    final key = '${l.linkId}|${l.path}|${l.deferred}';
    final now = clock();
    final again = key == _lastKey && now.difference(_lastKeyAt) < const Duration(seconds: 2);
    _lastKey = key;
    _lastKeyAt = now;
    return !again;
  }

  /// Where this install came from: [InstallAttributed] with its link, [InstallOrganic], or
  /// [InstallUnavailable] with the reason and what to do. Waits for the first launch to find out
  /// (a few seconds at most); the same answer after. Never throws.
  Future<InstallResult> getInstallResult() async {
    try {
      final m = await Clearlook.channel.invokeMethod<Object?>('installResult');
      return InstallResult.fromMap(m);
    } catch (e) {
      if (kDebugMode) debugPrint('Clearlook: getInstallResult answered not_started ($e)');
      return InstallResult.fromMap(null);
    }
  }

  /// Every Clearlook link that opens the app while it runs, including the first one.
  Stream<ClearlookLink> get onLink => _links.stream;

  /// The link that opened the app (or that it was installed from), or null. Waits up to
  /// [launchWindow] after start for it; the same answer every time.
  Future<ClearlookLink?> getInitialLink() => _first.future;

  /// For apps moved from flutter_branch_sdk: FlutterBranchSdk.listSession() as Clearlook. The link
  /// that opened the app first, then every one after, each as [ClearlookLink.branchParams], so a
  /// listener that reads data['+clicked_branch_link'] or data['\$deeplink_path'] works unchanged.
  Stream<Map<dynamic, dynamic>> branchSession() {
    late StreamController<Map<dynamic, dynamic>> c;
    StreamSubscription<ClearlookLink>? sub;
    String? firstKey;
    c = StreamController<Map<dynamic, dynamic>>(
      onListen: () {
        sub = onLink.listen((l) {
          final k = '${l.linkId}|${l.path}|${l.deferred}';
          if (k == firstKey) {
            firstKey = null; // the first link, already given
            return;
          }
          c.add(l.branchParams);
        });
        getInitialLink().then((l) {
          if (l != null && !c.isClosed) {
            firstKey = '${l.linkId}|${l.path}|${l.deferred}';
            c.add(l.branchParams);
          }
        }, onError: (_) {});
      },
      onCancel: () => sub?.cancel(),
    );
    return c.stream;
  }

  /// For apps moved from flutter_branch_sdk: FlutterBranchSdk.getLatestReferringParams(). The
  /// link the app opened with as [ClearlookLink.branchParams], or {'+clicked_branch_link': false}.
  Future<Map<dynamic, dynamic>> getLatestReferringParams() async {
    final l = await getInitialLink();
    return l?.branchParams ?? {'+clicked_branch_link': false};
  }

  /// A link to a page of your app. Short (https://go.yourapp.com/~…) unless [short] is false or
  /// the server can't be reached, then the long form, which works just the same.
  Future<String> createLink({
    required String domain,
    required String link,
    String? androidPackage,
    String? androidFallback,
    int? androidMinVersion,
    String? iosBundleId,
    String? iosFallback,
    String? iosMinVersion,
    String? iosScheme,
    String? appStoreId,
    String? desktopFallback,
    bool skipPreview = false,
    String? title,
    String? description,
    String? image,
    Map<String, String> utm = const {},
    bool short = true,
  }) async {
    final long = buildLongLink(
      domain: domain,
      link: link,
      androidPackage: androidPackage,
      androidFallback: androidFallback,
      androidMinVersion: androidMinVersion,
      iosBundleId: iosBundleId,
      iosFallback: iosFallback,
      iosMinVersion: iosMinVersion,
      iosScheme: iosScheme,
      appStoreId: appStoreId,
      desktopFallback: desktopFallback,
      skipPreview: skipPreview,
      title: title,
      description: description,
      image: image,
      utm: utm,
    );
    if (!short || _key.isEmpty) return long;
    try {
      final body = await _http('POST', '/api/mobile/v1/links', jsonEncode({'long_link': long}));
      final s = body?['short_url'];
      if (s is String && s.startsWith('https://')) return s;
    } catch (_) {}
    return long;
  }

  /// The referral kit: a link that invites someone on behalf of the person signed in
  /// ([Clearlook.setUserId] first). The same person and page always get the same link. Null when
  /// there's no user id yet or the server can't be reached: don't share a plain link then, or the
  /// invite won't be credited.
  ///
  /// ```dart
  /// final url = await ClearlookLinks.instance.createInviteLink(domain: 'go.yourapp.com', link: 'https://yourapp.com/invite');
  /// if (url != null) Share.share('Join me: $url');
  /// ```
  Future<String?> createInviteLink({
    required String domain,
    required String link,
    String? title,
    String? description,
    String? image,
    Map<String, String> utm = const {},
  }) async {
    final long = buildLongLink(domain: domain, link: link, title: title, description: description, image: image, utm: utm);
    try {
      return await Clearlook.channel.invokeMethod<String>('inviteLink', {'longLink': long});
    } catch (_) {
      return null;
    }
  }

  /// The invitee did the thing you reward (default `signup`): their inviter is credited, once.
  /// Call it after [Clearlook.setUserId]. It waits and retries when offline. For rewards worth
  /// money, confirm from your server too (POST /api/v1/referrals/qualify with a secret key).
  Future<void> qualifyReferral([String event = 'signup']) => Clearlook._call('qualifyReferral', {'event': event});

  /// A wa.me address that opens WhatsApp with [message] and [link] ready to send; the person
  /// picks the chat, or [to] (a number with its country code) names one. Open it with
  /// url_launcher. Taps on the link count as WhatsApp in Clearlook and open your app on the
  /// right screen. Put {link} in [message] to place the link inside it.
  static Uri whatsAppShareUrl(String link, {String message = '', String to = ''}) {
    final marked = link.contains('?') ? '$link&wa=1' : '$link?wa=1';
    final m = message.trim();
    final text = m.isEmpty ? marked : (m.contains('{link}') ? m.replaceFirst('{link}', marked) : '$m\n$marked');
    final number = to.replaceAll(RegExp(r'[^0-9]'), '').replaceFirst(RegExp(r'^0+'), '');
    return Uri.parse('https://wa.me/$number?text=${Uri.encodeComponent(text)}');
  }

  /// The long form, built on the phone: the same parameters Firebase Dynamic Links used.
  static String buildLongLink({
    required String domain,
    required String link,
    String? androidPackage,
    String? androidFallback,
    int? androidMinVersion,
    String? iosBundleId,
    String? iosFallback,
    String? iosMinVersion,
    String? iosScheme,
    String? appStoreId,
    String? desktopFallback,
    bool skipPreview = false,
    String? title,
    String? description,
    String? image,
    Map<String, String> utm = const {},
  }) {
    final q = <String, String>{'link': link};
    void put(String k, Object? v) {
      if (v != null && '$v'.isNotEmpty) q[k] = '$v';
    }

    put('apn', androidPackage);
    put('afl', androidFallback);
    put('amv', androidMinVersion);
    put('ibi', iosBundleId);
    put('ifl', iosFallback);
    put('imv', iosMinVersion);
    put('ius', iosScheme);
    put('isi', appStoreId);
    put('ofl', desktopFallback);
    if (skipPreview) q['efr'] = '1';
    put('st', title);
    put('sd', description);
    put('si', image);
    for (final k in (utm.keys.toList()..sort())) {
      put(k.startsWith('utm_') ? k : 'utm_$k', utm[k]);
    }
    final host = domain.replaceFirst(RegExp(r'^https?://'), '').split('/').first;
    return Uri(scheme: 'https', host: host, path: '/', queryParameters: q).toString();
  }

  /// Firebase Auth's email links stay with Firebase Auth.
  static bool isAuthLink(Uri u) => u.path.startsWith('/__/auth/') || u.path == '/__/auth';

  void _start(String key, ClearlookOptions o) {
    if (_started) return;
    _started = true;
    _key = key;
    _host = (o.host ?? _host).replaceFirst(RegExp(r'/+$'), '');
    _domains = o.linkDomains.map((d) => d.toLowerCase()).toList();
    Timer(launchWindow, () {
      if (!_first.isCompleted) _first.complete(null);
    });
    if (!kIsWeb && Platform.isIOS) {
      try {
        AppLinks().uriLinkStream.listen(_fromIOS, onError: (_) {});
      } catch (_) {}
      if (o.iosDeferral) {
        _fromPasteboard();
      } else {
        _installSeen(deferral: false);
      }
    }
  }

  /// iPhone, opt in: the link copied on its page before the install, read once on the first launch
  Future<void> _fromPasteboard() async {
    var copiedSeen = false;
    try {
      final copied = await Clearlook.channel.invokeMethod<String>('pasteLink', {'domains': _domains});
      if (copied == null || copied.isEmpty) return await _installSeen(deferral: true);
      copiedSeen = true;
      final (code, m) = await _httpCode('POST', '/api/mobile/v1/links/resolve-install', jsonEncode({'referrer': copied}));
      if (m == null) return await _installSeen(deferral: true, copied: true, status: code);
      final link = ClearlookLink.fromMap({
        'linkId': m['link_id'],
        'url': m['url'],
        'path': m['path'],
        'utm': m['utm'],
        'campaign': m['campaign'],
        'deferred': true,
      });
      if (link == null) return await _installSeen(deferral: true, copied: true, status: code);
      await _installSeen(deferral: true, copied: true, status: code, link: link);
      if (m['invite'] == true) await Clearlook._call('referralOpened', {'linkId': link.linkId, 'clickId': '${m['click_id'] ?? ''}'});
      await Clearlook._call('deepLink', {'url': copied, 'linkId': link.linkId, 'deferred': true, 'clickId': '${m['click_id'] ?? ''}'});
      Clearlook._deliver(link);
    } catch (e, s) {
      if (kDebugMode) debugPrint('Clearlook: copied link ignored ($e)');
      _installSeen(deferral: true, copied: copiedSeen);
      Clearlook._error(e, s, fatal: false);
    }
  }

  void _add(ClearlookLink link) {
    if (!_first.isCompleted) _first.complete(link);
    _links.add(link);
  }

  /// iPhone: a Universal Link opened the app; the server says which link it is
  Future<void> _fromIOS(Uri u) async {
    try {
      if (u.scheme != 'https' || isAuthLink(u)) return;
      if (_domains.isNotEmpty && !_domains.contains(u.host.toLowerCase())) return;
      // app_links can hand the opening link twice (start and stream)
      final now = DateTime.now();
      if (u == _lastUri && now.difference(_lastAt) < const Duration(seconds: 2)) return;
      _lastUri = u;
      _lastAt = now;
      final m = await _http('GET', '/api/mobile/v1/link?url=${Uri.encodeQueryComponent(u.toString())}', null);
      if (m == null) return;
      final link = ClearlookLink.fromMap({
        'linkId': m['link_id'],
        'url': m['url'],
        'path': m['path'],
        'utm': m['utm'],
        'campaign': m['campaign'],
        'deferred': false,
      });
      if (link == null) return;
      if (m['invite'] == true) await Clearlook._call('referralOpened', {'linkId': link.linkId, 'clickId': ''});
      await Clearlook._call('deepLink', {'url': u.toString(), 'linkId': link.linkId});
      Clearlook._deliver(link);
    } catch (e, s) {
      if (kDebugMode) debugPrint('Clearlook: link ignored ($e)');
      Clearlook._error(e, s, fatal: false);
    }
  }

  /// iPhone: tells the native SDK what the first launch found, so getInstallResult can answer
  Future<void> _installSeen({required bool deferral, bool copied = false, int status = 0, ClearlookLink? link}) => Clearlook._call('installSeen', {
        'deferral': deferral,
        'copied': copied,
        'status': status,
        if (link != null) 'link': {'url': link.url, 'path': link.path, 'linkId': link.linkId, 'utm': link.utm, 'campaign': link.campaign, 'deferred': true},
      });

  Future<Map<String, dynamic>?> _http(String method, String path, String? body) async {
    final (code, m) = await _httpCode(method, path, body);
    return code >= 200 && code < 300 ? m : null;
  }

  /// the status (0 when the server wasn't reached) and the answer
  Future<(int, Map<String, dynamic>?)> _httpCode(String method, String path, String? body) async {
    try {
      return await _send(method, path, body);
    } catch (_) {
      return (0, null);
    }
  }

  Future<(int, Map<String, dynamic>?)> _send(String method, String path, String? body) async {
    final c = HttpClient()..connectionTimeout = const Duration(seconds: 5);
    try {
      final r = await c.openUrl(method, Uri.parse('$_host$path')).timeout(const Duration(seconds: 6));
      r.headers.set('X-Clearlook-Key', _key);
      r.headers.set('X-Clearlook-Sdk', '${!kIsWeb && Platform.isIOS ? 'ios' : 'android'}/flutter-$clearlookFlutterVersion');
      if (body != null) {
        r.headers.contentType = ContentType.json;
        r.write(body);
      }
      final res = await r.close().timeout(const Duration(seconds: 6));
      final text = await res.transform(utf8.decoder).join();
      if (res.statusCode >= 300) return (res.statusCode, null);
      final v = jsonDecode(text);
      return (res.statusCode, v is Map<String, dynamic> ? v : null);
    } finally {
      c.close();
    }
  }

  @visibleForTesting
  void resetForTest() {
    _started = false;
    _lastKey = null;
  }
}

/// Records screens as the app navigates: add it to MaterialApp.navigatorObservers, or to
/// GoRouter(observers: [...]). A route's name is its settings.name (go_router passes the path name).
class ClearlookObserver extends RouteObserver<ModalRoute<dynamic>> {
  ClearlookObserver({this.nameOf});

  /// Your own naming, for routes without a name.
  final String? Function(Route<dynamic> route)? nameOf;

  String? _name(Route<dynamic>? r) {
    if (r == null || r is PopupRoute) return null; // dialogs and menus are not screens
    final n = nameOf?.call(r) ?? r.settings.name;
    if (n == null || n.isEmpty) return null;
    return n == '/' ? 'Home' : n;
  }

  void _show(Route<dynamic>? r) {
    final n = _name(r);
    if (n != null) Clearlook.screen(n);
  }

  @override
  void didPush(Route<dynamic> route, Route<dynamic>? previousRoute) {
    super.didPush(route, previousRoute);
    _show(route);
  }

  @override
  void didReplace({Route<dynamic>? newRoute, Route<dynamic>? oldRoute}) {
    super.didReplace(newRoute: newRoute, oldRoute: oldRoute);
    _show(newRoute);
  }

  @override
  void didPop(Route<dynamic> route, Route<dynamic>? previousRoute) {
    super.didPop(route, previousRoute);
    if (route is! PopupRoute) _show(previousRoute);
  }
}
