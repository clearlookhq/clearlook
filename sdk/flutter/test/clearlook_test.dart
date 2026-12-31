import 'package:clearlook/clearlook.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final calls = <MethodCall>[];
  Object? installAnswer;

  setUp(() {
    calls.clear();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(Clearlook.channel, (c) async {
      calls.add(c);
      if (c.method == 'inviteLink') return 'https://go.shop.example/~rabc';
      if (c.method == 'installResult') return installAnswer;
      return c.method == 'isOptedOut' ? false : null;
    });
  });

  test('init once, then track', () async {
    await Clearlook.init('pk_live_test', const ClearlookOptions(crashes: false));
    await Clearlook.init('pk_live_other');
    await Clearlook.track('order_placed', {'value': 5000, 'currency': 'NGN'});
    expect(calls.where((c) => c.method == 'init').length, 1);
    final init = calls.first.arguments as Map;
    expect(init['key'], 'pk_live_test');
    expect(init['wrapper'], 'flutter/$clearlookFlutterVersion');
    expect(calls.last.method, 'track');
    expect((calls.last.arguments as Map)['props'], {'value': 5000, 'currency': 'NGN'});
  });

  test('a missing native side never throws', () async {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(Clearlook.channel, null);
    await Clearlook.track('x');
    expect(await Clearlook.isOptedOut(), false);
  });

  test('errors carry parsed frames', () async {
    await Clearlook.captureError(StateError('Basket is empty'), StackTrace.fromString('''
#0      Checkout.pay (package:shop/checkout.dart:42:7)
#1      _rootRun (dart:async/zone.dart:1399:13)
#2      Widget.build (package:flutter/src/widgets/framework.dart:10:2)'''));
    final a = calls.last.arguments as Map;
    expect(calls.last.method, 'captureError');
    expect(a['type'], 'dart');
    expect(a['exceptionType'], 'StateError');
    expect(a['fatal'], false);
    final frames = (a['frames'] as List).cast<Map>();
    expect(frames.length, 3);
    expect(frames[0], {'module': 'Checkout', 'function': 'pay', 'file': 'package:shop/checkout.dart', 'line': 42, 'in_app': true});
    expect(frames[1]['in_app'], false);
    expect(frames[2]['in_app'], false);
  });

  testWidgets('the observer records named screens, not dialogs', (tester) async {
    final nav = GlobalKey<NavigatorState>();
    await tester.pumpWidget(MaterialApp(
      navigatorKey: nav,
      navigatorObservers: [ClearlookObserver()],
      routes: {'/': (_) => const Text('home'), '/checkout': (_) => const Text('checkout')},
    ));
    nav.currentState!.pushNamed('/checkout');
    await tester.pumpAndSettle();
    showDialog<void>(context: nav.currentContext!, builder: (_) => const Text('dialog'));
    await tester.pumpAndSettle();
    nav.currentState!.pop();
    await tester.pumpAndSettle();
    nav.currentState!.pop();
    await tester.pumpAndSettle();
    final screens = calls.where((c) => c.method == 'screen').map((c) => (c.arguments as Map)['name']).toList();
    expect(screens, ['Home', '/checkout', 'Home']);
  });

  test('contact taps go to the native side, which keeps the channel only', () async {
    await Clearlook.contactTapped('https://wa.me/2348012345678');
    expect(calls.last.method, 'contact');
  });

  test('offset stacks from --split-debug-info builds keep the build ID and offsets', () {
    const t = '''*** *** *** *** *** *** *** *** *** *** *** *** *** *** *** ***
pid: 1234, tid: 5678, name 1.ui
os: android arch: arm64 comp: yes sim: no
build_id: '6a82acfb4d4b4b6c6fc1a4d9a3ac1d7e'
isolate_dso_base: 7b2b3d5000, vm_dso_base: 7b2b3d5000
isolate_instructions: 7b2b3dd000, vm_instructions: 7b2b3d8000
    #00 abs 0000007b2b6c8e9b virt 00000000002f3e9b _kDartIsolateSnapshotInstructions+0x2a0e9b
    #01 abs 0000007b2b5c1f47 _kDartIsolateSnapshotInstructions+0x199f47''';
    final f = parseStack(StackTrace.fromString(t));
    expect(f.length, 2);
    expect(f[0]['address'], '0x2f3e9b');
    expect(f[0]['image_uuid'], '6a82acfb-4d4b-4b6c-6fc1-a4d9a3ac1d7e');
    expect(f[0]['image_addr'], '0x0');
    expect(f[1]['address'], '0x1ecf47'); // from abs minus the base when virt is missing
  });

  test('a link that arrives before onLink waits for it', () async {
    final got = <ClearlookLink>[];
    await Clearlook.deliverForTest(const MethodCall('link', {'url': 'https://shop.example/p/42', 'path': '/p/42', 'linkId': 'lnk_a', 'utm': {'source': 'ig'}, 'campaign': 'drop', 'deferred': true}));
    Clearlook.onLink(got.add);
    expect(got.single.path, '/p/42');
    expect(got.single.deferred, true);
    expect(got.single.utm, {'source': 'ig'});
    await Clearlook.deliverForTest(const MethodCall('link', {'path': '/x'})); // no link id: ignored
    await Clearlook.deliverForTest(const MethodCall('link', {'url': 'https://shop.example/', 'path': '/', 'linkId': 'lnk_b'}));
    expect(got.map((l) => l.linkId), ['lnk_a', 'lnk_b']);
  });

  test('link domains go to the native side', () {
    expect(const ClearlookOptions(linkDomains: ['go.shop.example']).toMap()['linkDomains'], ['go.shop.example']);
  });

  test('ClearlookLinks: the first link, the stream, and Firebase-shaped long links', () async {
    await Clearlook.init('pk_live_test', const ClearlookOptions(crashes: false, linkDomains: ['go.shop.example']));
    final seen = <ClearlookLink>[];
    final sub = ClearlookLinks.instance.onLink.listen(seen.add);
    await Clearlook.deliverForTest(const MethodCall('link', {'linkId': 'lnk_1', 'url': 'https://shop.example/p/1', 'path': '/p/1', 'deferred': true}));
    // the first link since start (an earlier test may have delivered one before this)
    final first = await ClearlookLinks.instance.getInitialLink();
    expect(first, isNotNull);
    await Clearlook.deliverForTest(const MethodCall('link', {'linkId': 'lnk_2', 'url': 'https://shop.example/p/2', 'path': '/p/2'}));
    await Future<void>.delayed(Duration.zero);
    expect(seen.map((l) => l.linkId), ['lnk_1', 'lnk_2']);
    expect((await ClearlookLinks.instance.getInitialLink())?.linkId, first?.linkId);
    expect(seen.first.deferred, true);
    await sub.cancel();

    final long = Uri.parse(ClearlookLinks.buildLongLink(
      domain: 'https://go.shop.example',
      link: 'https://shop.example/p/1?size=42',
      androidPackage: 'com.shop.app',
      androidMinVersion: 42,
      iosBundleId: 'com.shop.app',
      appStoreId: '1234567890',
      skipPreview: true,
      title: 'New shoes',
      utm: {'source': 'app', 'utm_campaign': 'share'},
    ));
    expect(long.host, 'go.shop.example');
    expect(long.queryParameters['link'], 'https://shop.example/p/1?size=42');
    expect(long.queryParameters['apn'], 'com.shop.app');
    expect(long.queryParameters['amv'], '42');
    expect(long.queryParameters['isi'], '1234567890');
    expect(long.queryParameters['efr'], '1');
    expect(long.queryParameters['st'], 'New shoes');
    expect(long.queryParameters['utm_source'], 'app');
    expect(long.queryParameters['utm_campaign'], 'share');
    expect(ClearlookLinks.isAuthLink(Uri.parse('https://go.shop.example/__/auth/links?oobCode=x')), true);
    expect(ClearlookLinks.isAuthLink(Uri.parse('https://go.shop.example/p/1')), false);
  });

  test('the referral kit goes through the native core', () async {
    await Clearlook.setUserId('u_ada');
    expect(calls.last.method, 'setUserId');
    expect((calls.last.arguments as Map)['userId'], 'u_ada');
    final url = await ClearlookLinks.instance.createInviteLink(domain: 'go.shop.example', link: 'https://shop.example/invite', title: 'Join');
    expect(url, 'https://go.shop.example/~rabc');
    final long = Uri.parse((calls.last.arguments as Map)['longLink'] as String);
    expect(long.queryParameters['link'], 'https://shop.example/invite');
    expect(long.queryParameters['st'], 'Join');
    await ClearlookLinks.instance.qualifyReferral();
    expect(calls.last.method, 'qualifyReferral');
    expect((calls.last.arguments as Map)['event'], 'signup');
    // no native side: null, never a throw
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(Clearlook.channel, null);
    expect(await ClearlookLinks.instance.createInviteLink(domain: 'go.shop.example', link: 'https://shop.example/invite'), null);
  });

  test('getInstallResult: every answer, and never a throw', () async {
    installAnswer = {
      'status': 'attributed',
      'link': {'url': 'https://shop.example/p/9', 'path': '/p/9', 'linkId': 'lnk_9', 'utm': {'source': 'ig'}, 'campaign': 'drop', 'deferred': true},
    };
    final a = await ClearlookLinks.instance.getInstallResult();
    expect(a, isA<InstallAttributed>());
    expect((a as InstallAttributed).link.path, '/p/9');
    expect(a.link.deferred, true);
    installAnswer = {'status': 'organic'};
    expect(await ClearlookLinks.instance.getInstallResult(), isA<InstallOrganic>());
    installAnswer = {'status': 'unavailable', 'reason': 'simulator', 'message': 'This is an emulator without Google Play.'};
    final u = await ClearlookLinks.instance.getInstallResult() as InstallUnavailable;
    expect(u.reason, 'simulator');
    expect(u.message, contains('emulator'));
    // a garbled answer, then no native side at all: not_started, never a throw
    installAnswer = 'nonsense';
    expect((await ClearlookLinks.instance.getInstallResult() as InstallUnavailable).reason, 'not_started');
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(Clearlook.channel, null);
    expect((await ClearlookLinks.instance.getInstallResult() as InstallUnavailable).reason, 'not_started');
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(Clearlook.channel, (c) async => throw PlatformException(code: 'boom'));
    expect((await ClearlookLinks.instance.getInstallResult() as InstallUnavailable).reason, 'not_started');
  });

  test('the same link twice within 2 seconds (router and SDK both firing) is handled once', () async {
    var now = DateTime(2026, 12, 16, 10);
    ClearlookLinks.instance.clock = () => now;
    final got = <String>[];
    Clearlook.onLink((l) => got.add(l.path));
    const open = MethodCall('link', {'url': 'https://shop.example/p/5', 'path': '/p/5', 'linkId': 'lnk_5'});
    await Clearlook.deliverForTest(open);
    now = now.add(const Duration(milliseconds: 300));
    await Clearlook.deliverForTest(open); // the second hand-over: dropped
    now = now.add(const Duration(milliseconds: 1600));
    await Clearlook.deliverForTest(open); // still within 2 s of the last
    await Clearlook.deliverForTest(const MethodCall('link', {'url': 'https://shop.example/p/6', 'path': '/p/6', 'linkId': 'lnk_6'}));
    now = now.add(const Duration(seconds: 3));
    await Clearlook.deliverForTest(open); // tapped again later: a new open
    expect(got, ['/p/5', '/p/6', '/p/5']);
    ClearlookLinks.instance.clock = DateTime.now;
  });

  test('WhatsApp share: the message, the marked link, one chat or any', () {
    expect(ClearlookLinks.whatsAppShareUrl('https://go.shop.example/shoes', message: 'New shoes', to: '+234 801 234 5678').toString(), 'https://wa.me/2348012345678?text=New%20shoes%0Ahttps%3A%2F%2Fgo.shop.example%2Fshoes%3Fwa%3D1');
    expect(ClearlookLinks.whatsAppShareUrl('https://go.shop.example/shoes?x=1').toString(), 'https://wa.me/?text=https%3A%2F%2Fgo.shop.example%2Fshoes%3Fx%3D1%26wa%3D1');
    expect(Uri.parse(ClearlookLinks.whatsAppShareUrl('https://go.shop.example/s', message: 'Get it: {link} now').toString()).queryParameters['text'], 'Get it: https://go.shop.example/s?wa=1 now');
  });

  test('moved from Firebase and Branch: .link and branchParams', () {
    final l = ClearlookLink.fromMap(const {
      'linkId': 'lnk_9', 'url': 'https://shop.example/product/42?coupon=SPRING', 'path': '/product/42?coupon=SPRING',
      'utm': {'source': 'instagram', 'medium': 'social', 'campaign': 'spring'}, 'deferred': true,
    })!;
    expect(l.link.path, '/product/42');
    expect(l.link.queryParameters['coupon'], 'SPRING');
    final b = l.branchParams;
    expect(b['+clicked_branch_link'], true);
    expect(b['+is_first_session'], true);
    expect(b['\$deeplink_path'], 'product/42');
    expect(b['coupon'], 'SPRING');
    expect(b['~campaign'], 'spring');
    expect(b['~channel'], 'instagram');
    expect(b['~feature'], 'social');
  });

  test('branchSession gives the first link once, then the rest', () async {
    await Clearlook.init('pk_live_test', const ClearlookOptions(crashes: false));
    final first = await ClearlookLinks.instance.getInitialLink();
    final got = <Map<dynamic, dynamic>>[];
    final sub = ClearlookLinks.instance.branchSession().listen(got.add);
    await Future<void>.delayed(Duration.zero);
    await Clearlook.deliverForTest(const MethodCall('link', {'linkId': 'lnk_b9', 'url': 'https://shop.example/p/9', 'path': '/p/9'}));
    await Future<void>.delayed(Duration.zero);
    expect(got.last['\$deeplink_path'], 'p/9');
    expect(got.length, first == null ? 1 : 2);
    await sub.cancel();
    final latest = await ClearlookLinks.instance.getLatestReferringParams();
    expect(latest['+clicked_branch_link'], first != null);
  });
}
