import 'package:firebase_dynamic_links/firebase_dynamic_links.dart';
import 'package:flutter/material.dart';

import 'share.dart';

final navigatorKey = GlobalKey<NavigatorState>();

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(const ShopApp());

  final PendingDynamicLinkData? first = await FirebaseDynamicLinks.instance.getInitialLink();
  if (first != null) open(first);
  FirebaseDynamicLinks.instance.onLink.listen(open).onError((Object e) => debugPrint('link failed: $e'));
}

void open(PendingDynamicLinkData data) {
  final Uri deepLink = data.link;
  final source = data.utmParameters['utm_source'];
  if (source != null) debugPrint('opened from $source');
  navigatorKey.currentState?.pushNamed(deepLink.path);
}

class ShopApp extends StatelessWidget {
  const ShopApp({super.key});

  @override
  Widget build(BuildContext context) => MaterialApp(
        navigatorKey: navigatorKey,
        onGenerateRoute: (s) => MaterialPageRoute(
          builder: (_) => Scaffold(
            body: Center(child: TextButton(onPressed: () => shareLink('42'), child: Text(s.name ?? '/'))),
          ),
        ),
      );
}
