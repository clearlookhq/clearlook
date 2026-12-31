import 'package:clearlook/clearlook.dart';
import 'package:flutter/material.dart';

/// Clearlook's test app: every button exercises one part of the SDK.
void main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await Clearlook.init(
    const String.fromEnvironment('CLEARLOOK_KEY', defaultValue: ''),
    const ClearlookOptions(host: String.fromEnvironment('CLEARLOOK_HOST', defaultValue: 'http://10.0.2.2:8100'), appPackage: 'example'),
  );
  runApp(const ShopApp());
}

class ShopApp extends StatelessWidget {
  const ShopApp({super.key});

  @override
  Widget build(BuildContext context) => MaterialApp(
        title: 'Clearlook test shop',
        navigatorObservers: [ClearlookObserver()],
        routes: {'/': (_) => const Home(), '/checkout': (_) => const Checkout()},
      );
}

class Home extends StatelessWidget {
  const Home({super.key});

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(title: const Text('Shop')),
        body: ListView(padding: const EdgeInsets.all(16), children: [
          FilledButton(onPressed: () => Navigator.pushNamed(context, '/checkout'), child: const Text('Go to checkout')),
          OutlinedButton(onPressed: () => Clearlook.track('order_placed', {'value': 5000, 'currency': 'NGN'}), child: const Text('Track an order')),
          OutlinedButton(onPressed: () => Clearlook.contactTapped('https://wa.me/2348012345678'), child: const Text('WhatsApp us')),
          OutlinedButton(onPressed: () => throw StateError('Basket is empty'), child: const Text('Throw a Dart error')),
          OutlinedButton(onPressed: Clearlook.testCrash, child: const Text('Test crash (debug only)')),
        ]),
      );
}

class Checkout extends StatelessWidget {
  const Checkout({super.key});

  @override
  Widget build(BuildContext context) => Scaffold(appBar: AppBar(title: const Text('Checkout')), body: const Center(child: Text('Pay')));
}
