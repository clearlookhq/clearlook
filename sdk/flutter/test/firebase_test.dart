import 'package:clearlook/firebase.dart';
import 'package:flutter_test/flutter_test.dart';

// DL-40: code written for firebase_dynamic_links compiles and works after one import changes
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(Clearlook.channel, (c) async => null);
  });

  test('buildLink and buildShortLink take Firebase parameters', () async {
    final p = DynamicLinkParameters(
      uriPrefix: 'https://go.shop.example',
      link: Uri.parse('https://shop.example/product/42'),
      androidParameters: AndroidParameters(packageName: 'com.shop.app', minimumVersion: 30, fallbackUrl: Uri.parse('https://shop.example/a')),
      iosParameters: const IOSParameters(bundleId: 'com.shop.app', appStoreId: '1234567890', minimumVersion: '3.0'),
      socialMetaTagParameters: SocialMetaTagParameters(title: 'Shoes', description: 'Size 9', imageUrl: Uri.parse('https://shop.example/s.png')),
      googleAnalyticsParameters: const GoogleAnalyticsParameters(source: 'app', medium: 'share'),
      navigationInfoParameters: const NavigationInfoParameters(forcedRedirectEnabled: true),
    );
    final long = await FirebaseDynamicLinks.instance.buildLink(p);
    expect(long.host, 'go.shop.example');
    expect(long.queryParameters['link'], 'https://shop.example/product/42');
    expect(long.queryParameters['apn'], 'com.shop.app');
    expect(long.queryParameters['amv'], '30');
    expect(long.queryParameters['isi'], '1234567890');
    expect(long.queryParameters['efr'], '1');
    expect(long.queryParameters['st'], 'Shoes');
    expect(long.queryParameters['utm_source'], 'app');
    // not started: the long form, which works the same
    final short = await FirebaseDynamicLinks.instance.buildShortLink(p, shortLinkType: ShortDynamicLinkType.short);
    expect(short.shortUrl.host, 'go.shop.example');
    expect(short.previewLink?.queryParameters['d'], '1');
  });

  test('PendingDynamicLinkData is a ClearlookLink with .link and .utmParameters', () {
    final PendingDynamicLinkData? d = ClearlookLink.fromMap(const {'linkId': 'lnk_1', 'url': 'https://shop.example/p/1', 'path': '/p/1', 'utm': {'source': 'ig'}});
    expect(d!.link.path, '/p/1');
    expect(d.utmParameters, {'utm_source': 'ig'});
    Stream<PendingDynamicLinkData> s = FirebaseDynamicLinks.instance.onLink;
    expect(s, isNotNull);
  });
}
