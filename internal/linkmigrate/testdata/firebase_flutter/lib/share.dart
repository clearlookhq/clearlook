import 'package:firebase_dynamic_links/firebase_dynamic_links.dart';

/// A link to a product, for the share sheet.
Future<Uri> shareLink(String productId) async {
  final params = DynamicLinkParameters(
    uriPrefix: 'https://shopapp.page.link',
    link: Uri.parse('https://shop.example/product/$productId'),
    androidParameters: const AndroidParameters(packageName: 'com.shop.app', minimumVersion: 30),
    iosParameters: const IOSParameters(bundleId: 'com.shop.app', appStoreId: '1234567890'),
    socialMetaTagParameters: SocialMetaTagParameters(title: 'Look at this', imageUrl: Uri.parse('https://shop.example/p/$productId.jpg')),
  );
  final ShortDynamicLink short = await FirebaseDynamicLinks.instance.buildShortLink(params, shortLinkType: ShortDynamicLinkType.unguessable);
  return short.shortUrl;
}
