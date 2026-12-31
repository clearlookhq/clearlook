# Clearlook for Flutter

Who uses your app, which screens they visit, where it crashes, and who taps to call or WhatsApp you,
on Android and iOS, next to your website, in [Clearlook](https://clearlook.dev).

```dart
await Clearlook.init('pk_live_...');
runApp(MaterialApp(navigatorObservers: [ClearlookObserver()], home: Home()));
Clearlook.track('order_placed', {'value': 5000, 'currency': 'NGN'});
```

Guide: [docs.clearlook.dev/android](https://docs.clearlook.dev/android).

## Privacy

No advertising ID, no device ID and no consent popup needed: a random install id that changes every
day, the day of install kept on the phone for retention, and the sender's address used only for the
country. Emails, phone numbers and card numbers in properties are masked before anything is stored.

MIT licensed.
