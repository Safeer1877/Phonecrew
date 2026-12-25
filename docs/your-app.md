# Prepare your app

- **iPhone:** a simulator build, the `.app` from Xcode. Simulators can't run App
  Store downloads or `.ipa` files.
- **Android:** any APK that supports ARM phones, also a downloaded one. Android
  phones with Google services start fresh each time.

- **Widgets** on iPhones show as white boxes, because the service that draws them
  is off to save memory. If your app has a widget or a Live Activity, set
  `ios: {keep: [web, widgets]}` in `fleet.yaml`.

## Separate IPs

Each phone talks to its own port on your Mac. phonecrew passes the request to
your backend, online or on the Mac, with that phone's IP in the `X-Phone-IP`
header, and also in the usual `X-Forwarded-For` and `X-Real-IP`. Prefer
`X-Phone-IP` for an online backend, because hosting services often rewrite the
other two.

**1. Your app's test build must use the address it is given.** phonecrew passes
`BACKEND_URL` when the app starts:

```swift
// iPhone: iOS turns the launch argument into a setting for that launch only
let given = UserDefaults.standard.string(forKey: "BACKEND_URL") ?? ""
let base = given.isEmpty ? "https://api.example.com" : given
```
```kotlin
// Android, in the first activity
val base = intent.getStringExtra("BACKEND_URL").orEmpty().ifEmpty { "https://api.example.com" }
```

The address is plain `http://localhost`, so allow that in the test build only:
`NSAllowsLocalNetworking` on iPhone, a debug network security config on Android.
Without a test backend in the setup, `BACKEND_URL` is missing or empty, and the
app uses its usual address. If an app never uses the relay, a script run prints a warning. The apps in
[`e2e`](../e2e) are small working examples for both.

An app that you can't change, such as a downloaded one, still runs and can be
scripted, but its phones all show your Mac's own IP.

The relay also carries live connections (WebSockets), and adjusts redirects and
cookies so logins keep working. It can't change full addresses written inside
your backend's replies: an app that follows those leaves the relay.

**2. Your test backend must trust the header.** Accept it only together with a
secret, such as the `X-Relay-Key` header in the [example file](../fleet.example.yaml).
**Never turn this on in production:** it lets the caller choose their own IP.

**Real public IPs** are needed only when something you don't control checks the
IP. Give the group one proxy per phone in the fleet file:

```yaml
proxies: [http://user:pass@proxy1.example:8080, http://user:pass@proxy2.example:8080]
```

## Signing in

Use test accounts, one per phone. For Google sign-in, use phones with Google
services. Google may block scripted sign-ins, so do the first sign-in by hand.

The logins are stored in `fleet.yaml` on your Mac, readable only by you. Reports
can contain what was typed, passwords included. Git ignores both.
