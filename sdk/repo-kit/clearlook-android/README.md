# Clearlook for Android

Who uses your app, which screens they visit, where it crashes or freezes, and who taps to call or
WhatsApp you, next to your website, in [Clearlook](https://clearlook.dev). About 90 KB in a release app.

```kotlin
dependencies { implementation("dev.clearlook:android:0.0.3") }

class App : Application() {
  override fun onCreate() { super.onCreate(); Clearlook.init(this, "pk_live_...") }
}

Clearlook.track("order_placed", mapOf("value" to 5000, "currency" to "NGN"))
```

Readable crashes from release builds: `plugins { id("dev.clearlook.gradle") version "0.0.1" }` sends
each build's mapping file (token from `CLEARLOOK_UPLOAD_TOKEN`). Full guide:
[docs.clearlook.dev/android](https://docs.clearlook.dev/android).

## Privacy

No advertising ID, no device ID and no consent popup needed: a random install id that changes every
day, the day of install kept on the phone for retention, and the sender's address used only for the
country. Emails, phone numbers and card numbers in properties are masked before anything is stored.

MIT licensed.
