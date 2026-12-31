# Prepare your app

- **iPhone:** a simulator build, the `.app` from Xcode. Simulators can't run App
  Store downloads or `.ipa` files.
- **Android:** any APK that matches the computer running it (`x86_64` on Intel/AMD Windows, Linux, and Intel Mac
  computers; `arm64-v8a` on Apple silicon Macs), or a universal APK that includes both.
- **Web app:** its address. Browser phones open it: they are real browsers in the
  size of a phone, not real phones, and each has its own storage and login. iPhones
  open it in Safari and Android phones in Chrome when you leave their app empty.
  Checks and scripts then work on the website.

Phones keep their apps, accounts and data when they are switched off. If you would
rather have Android phones start clean every time, set `android: {fresh: true}` in
`fleet.yaml`.

**Light or complete iPhones.** A light iPhone leaves out Apple services that one app
under test rarely needs, so more phones fit on one computer. Widgets show as white boxes
on it, and Siri, Photos, Health and iCloud don't work. If your app needs one of
these, choose **Complete iPhone** for its group on the **Team** page. For widgets
alone, `ios: {keep: [web, widgets]}` in `fleet.yaml` is enough.

## Separate IPs

Each phone talks to its own port on your computer. Phonecrew passes the request to
your backend, online or on that computer, with that phone's IP in the `X-Phone-IP`
header, and also in the usual `X-Forwarded-For` and `X-Real-IP`. Prefer
`X-Phone-IP` for an online backend, because hosting services often rewrite the
other two.

**1. Your app's test build must use the address it is given.** Phonecrew passes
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
scripted, but its phones all show your computer's own IP.

The relay also carries live connections (WebSockets), and adjusts redirects and
cookies so logins keep working. It can't change full addresses written inside
your backend's replies: an app that follows those leaves the relay.

**2. Your test backend must trust the header.** Accept it only together with a
secret, such as the `X-Relay-Key` header in the [example file](examples/fleet.example.yaml).
**Never turn this on in production:** it lets the caller choose their own IP.

**Real public IPs** are needed only when something you don't control checks the
IP. On the Team page, press **Use a proxy for each phone** and give one address for
each phone, such as `http://user:password@proxy1.example:8080`. Browser phones then
use their proxy for everything, iPhones and Android phones for your test backend.

## Signing in

Use test accounts, one per phone. For Google sign-in, use phones with Google
services. Google may block scripted sign-ins, and sign-ins on browser phones, so do
the first sign-in by hand. It stays after that.

Permissions, such as the one for the camera, are given to your app when it is
installed. Questions that iOS and Android ask on their own are answered in about 30
languages: yes to what an app needs, no to offers. When a phone asks something else,
answer it once by hand, and the other phones do the same.

The ready-made checks find the sign-in behind an introduction, on two pages, or in a
frame. Two kinds of apps need your help:

- **An app that wants a code from a message or another app.** The check stops there
  and says so. Sign in once by hand, or let your test backend accept a fixed code.
- **An app that draws everything itself**, such as a game on a canvas. Phonecrew can't
  read its buttons, and the check says that nothing readable came up. You can still
  use such phones together by hand.

The logins are stored in `fleet.yaml` on your computer, readable only by you. Reports
and pictures can contain what was typed, passwords included. Git ignores both.
