/// Firebase Dynamic Links' shapes on Clearlook (Deep Links PRD DL-40), so code that built links
/// with firebase_dynamic_links keeps working after one import changes:
///
/// ```dart
/// import 'package:clearlook/firebase.dart'; // was package:firebase_dynamic_links/firebase_dynamic_links.dart
///
/// final short = await FirebaseDynamicLinks.instance.buildShortLink(DynamicLinkParameters(
///   uriPrefix: 'https://go.yourapp.com', // was https://yourapp.page.link
///   link: Uri.parse('https://yourapp.com/product/42'),
///   androidParameters: const AndroidParameters(packageName: 'com.yourapp'),
/// ));
/// ```
///
/// FirebaseDynamicLinks.instance is ClearlookLinks.instance; PendingDynamicLinkData is
/// ClearlookLink (with .link and .utmParameters as Firebase had them). Only uriPrefix changes:
/// Google's page.link domains can't be served by anyone else.
library clearlook_firebase;

import 'clearlook.dart';

export 'clearlook.dart';

/// Firebase's name for [ClearlookLinks]: FirebaseDynamicLinks.instance works as before.
typedef FirebaseDynamicLinks = ClearlookLinks;

/// Firebase's name for [ClearlookLink].
typedef PendingDynamicLinkData = ClearlookLink;

class DynamicLinkParameters {
  const DynamicLinkParameters({
    required this.uriPrefix,
    required this.link,
    this.androidParameters,
    this.iosParameters,
    this.socialMetaTagParameters,
    this.googleAnalyticsParameters,
    this.itunesConnectAnalyticsParameters,
    this.navigationInfoParameters,
    this.longDynamicLink,
  });

  /// Your Clearlook link domain, like https://go.yourapp.com.
  final String uriPrefix;
  final Uri link;
  final AndroidParameters? androidParameters;
  final IOSParameters? iosParameters;
  final SocialMetaTagParameters? socialMetaTagParameters;
  final GoogleAnalyticsParameters? googleAnalyticsParameters;
  final ITunesConnectAnalyticsParameters? itunesConnectAnalyticsParameters;
  final NavigationInfoParameters? navigationInfoParameters;

  /// Kept so code compiles; Clearlook builds the link from the parameters above.
  final Uri? longDynamicLink;
}

class AndroidParameters {
  const AndroidParameters({required this.packageName, this.fallbackUrl, this.minimumVersion});
  final String packageName;
  final Uri? fallbackUrl;
  final int? minimumVersion;
}

class IOSParameters {
  const IOSParameters({
    required this.bundleId,
    this.appStoreId,
    this.customScheme,
    this.fallbackUrl,
    this.ipadBundleId,
    this.ipadFallbackUrl,
    this.minimumVersion,
  });
  final String bundleId;
  final String? appStoreId;
  final String? customScheme;
  final Uri? fallbackUrl;

  /// Clearlook opens the same app on iPad; kept so code compiles.
  final String? ipadBundleId;
  final Uri? ipadFallbackUrl;
  final String? minimumVersion;
}

class SocialMetaTagParameters {
  const SocialMetaTagParameters({this.title, this.description, this.imageUrl});
  final String? title;
  final String? description;
  final Uri? imageUrl;
}

class GoogleAnalyticsParameters {
  const GoogleAnalyticsParameters({this.source, this.medium, this.campaign, this.term, this.content});
  final String? source;
  final String? medium;
  final String? campaign;
  final String? term;
  final String? content;
}

class ITunesConnectAnalyticsParameters {
  const ITunesConnectAnalyticsParameters({this.affiliateToken, this.campaignToken, this.providerToken});
  final String? affiliateToken;
  final String? campaignToken;
  final String? providerToken;
}

class NavigationInfoParameters {
  const NavigationInfoParameters({this.forcedRedirectEnabled = false});

  /// Skip the preview page and go straight to the store or app.
  final bool forcedRedirectEnabled;
}

enum ShortDynamicLinkType { short, unguessable }

class ShortDynamicLink {
  const ShortDynamicLink({required this.shortUrl, this.previewLink, this.warnings = const [], this.type = ShortDynamicLinkType.unguessable});
  final Uri shortUrl;

  /// The link with ?d=1: every phone's route for it.
  final Uri? previewLink;
  final List<String> warnings;
  final ShortDynamicLinkType type;
}

/// buildShortLink and buildLink, as firebase_dynamic_links had them.
extension ClearlookFirebaseLinks on ClearlookLinks {
  /// A short link, or the long form when the server can't be reached (it works the same).
  Future<ShortDynamicLink> buildShortLink(DynamicLinkParameters p, {ShortDynamicLinkType shortLinkType = ShortDynamicLinkType.unguessable}) async {
    final url = await createLink(
      domain: p.uriPrefix,
      link: p.link.toString(),
      androidPackage: p.androidParameters?.packageName,
      androidFallback: p.androidParameters?.fallbackUrl?.toString(),
      androidMinVersion: p.androidParameters?.minimumVersion,
      iosBundleId: p.iosParameters?.bundleId,
      iosFallback: p.iosParameters?.fallbackUrl?.toString(),
      iosMinVersion: p.iosParameters?.minimumVersion,
      iosScheme: p.iosParameters?.customScheme,
      appStoreId: p.iosParameters?.appStoreId,
      skipPreview: p.navigationInfoParameters?.forcedRedirectEnabled ?? false,
      title: p.socialMetaTagParameters?.title,
      description: p.socialMetaTagParameters?.description,
      image: p.socialMetaTagParameters?.imageUrl?.toString(),
      utm: _utm(p.googleAnalyticsParameters),
    );
    final u = Uri.parse(url);
    return ShortDynamicLink(shortUrl: u, previewLink: u.replace(queryParameters: {...u.queryParameters, 'd': '1'}), type: shortLinkType);
  }

  /// The long link, made on the phone.
  Future<Uri> buildLink(DynamicLinkParameters p) async => Uri.parse(ClearlookLinks.buildLongLink(
        domain: p.uriPrefix,
        link: p.link.toString(),
        androidPackage: p.androidParameters?.packageName,
        androidFallback: p.androidParameters?.fallbackUrl?.toString(),
        androidMinVersion: p.androidParameters?.minimumVersion,
        iosBundleId: p.iosParameters?.bundleId,
        iosFallback: p.iosParameters?.fallbackUrl?.toString(),
        iosMinVersion: p.iosParameters?.minimumVersion,
        iosScheme: p.iosParameters?.customScheme,
        appStoreId: p.iosParameters?.appStoreId,
        skipPreview: p.navigationInfoParameters?.forcedRedirectEnabled ?? false,
        title: p.socialMetaTagParameters?.title,
        description: p.socialMetaTagParameters?.description,
        image: p.socialMetaTagParameters?.imageUrl?.toString(),
        utm: _utm(p.googleAnalyticsParameters),
      ));
}

Map<String, String> _utm(GoogleAnalyticsParameters? g) {
  final m = <String, String>{};
  void put(String k, String? v) {
    if (v != null && v.isNotEmpty) m[k] = v;
  }

  put('source', g?.source);
  put('medium', g?.medium);
  put('campaign', g?.campaign);
  put('term', g?.term);
  put('content', g?.content);
  return m;
}
