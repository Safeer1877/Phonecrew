# phonecrew

Runs many light iPhone and Android simulators on one Mac. Each phone has its own
role, login and IP address. You can drive all of them together, one group, or
each one differently.

It is one small program with no background service. The phones themselves come
from free tools: Apple's simulator slimmed by
[SimSlim](https://github.com/MobAI-App/simslim), Google's emulator, or
[redroid](https://github.com/remote-android/redroid-doc) containers. Scripts are
[Maestro](https://docs.maestro.dev) files played by
[maestro-runner](https://github.com/devicelab-dev/maestro-runner).

> **Status:** the program's logic is tested with stand-ins for the phone tools.
> Tests on real simulators are set up but have not passed yet.

## Set up

1. Install Xcode, and Android Studio if you need Android.
2. Install the helpers:
   ```sh
   brew install go mobai-app/tap/simslim
   npm install -g maestro-runner
   ```
3. Build: `go build -o phonecrew .`
4. Copy `fleet.example.yaml` to `fleet.yaml` and edit it.
5. Run `./phonecrew check`. It lists anything that is missing.

## Use

```sh
./phonecrew plan                        # who is who; starts nothing
./phonecrew capacity                    # add phones one by one: how many fit?
./phonecrew up                          # start phones, install the app
./phonecrew run                         # every group plays its own script
./phonecrew run shift-day               # a scenario, step by step
./phonecrew run --only guards           # one group
./phonecrew run --only guards --flow flows/other.yaml
./phonecrew relay                       # keep the relay open to use phones by hand
./phonecrew status                      # who is running
./phonecrew do open myapp://inbox       # the same action on every phone
./phonecrew do shot screens             # a screenshot of every phone
./phonecrew down                        # switch off
./phonecrew down --erase                # switch off and delete the phones
```

phonecrew only touches phones it created. Their names start with `phonecrew.`
and your fleet's name. If you remove phones from the fleet file, `status` still
shows them and `down --erase` cleans them up.

`capacity` stops when free memory falls below `min_free_percent`, or when the Mac
has moved more than 2 GB to disk, because from then on the phones only seem to
fit. `up` checks free memory before each phone too.

A step starts only after the step before it passed on every phone. A script that
runs longer than `script_minutes` is stopped.

Scripts can use `${USERNAME}`, `${PASSWORD}`, `${ROLE}`, `${GROUP}`, `${PHONE}`,
`${PHONE_INDEX}`, `${PHONE_IP}`, `${APP_ID}`, `${BACKEND_URL}`, and anything
under a group's `env`.

## Installing your app

- **iPhone:** use a simulator build (the `.app` folder from Xcode). Simulators
  can't run App Store downloads or `.ipa` files.
- **Android:** any APK that supports ARM phones. Emulators open read-only, so
  they start clean each time; containers keep their data.

## Separate IPs

Each phone talks to its own port on your Mac. phonecrew passes the request to
your backend with that phone's IP in the `X-Phone-IP` header, and also in the
usual `X-Forwarded-For` and `X-Real-IP`. Prefer `X-Phone-IP` for an online
backend, because hosting services often rewrite the other two.

**1. Your app's test build must use the address it is given.** phonecrew passes
`BACKEND_URL` when the app starts:

```swift
// iPhone: iOS turns the launch argument into a setting for that launch only
let base = UserDefaults.standard.string(forKey: "BACKEND_URL") ?? "https://api.example.com"
```
```kotlin
// Android, in the first activity
val base = intent.getStringExtra("BACKEND_URL") ?: "https://api.example.com"
```

The address is plain `http://localhost`, so allow that in the test build only:
`NSAllowsLocalNetworking` on iPhone, a debug network security config on Android.
If an app never uses the relay, `run` prints a warning. The apps in
[`e2e`](e2e) are small working examples for both.

The relay also carries live connections (WebSockets), and adjusts redirects and
cookies so logins keep working. It can't change full addresses written inside
your backend's replies: an app that follows those leaves the relay.

**2. Your test backend must trust the header.** Accept it only together with a
secret, such as the `X-Relay-Key` header in the example file.
**Never turn this on in production:** it lets the caller choose their own IP.

**Real public IPs** are needed only when something you don't control checks the
IP. Give the group one proxy per phone:

```yaml
proxies: [http://user:pass@proxy1.example:8080, http://user:pass@proxy2.example:8080]
```

## Signing in

Use test accounts, one per phone. For Google sign-in on Android, use
`engine: emulator` with a Google APIs or Google Play virtual device, because the
containers have no Google services. Google may block scripted sign-ins, so check
those by hand.

Reports are saved in `.phonecrew/reports` and can contain what was typed,
passwords included. Git ignores that folder.

## Tests

- `go test -race ./...` checks the program's logic in a few seconds. It uses
  stand-ins for the phone tools and runs on every push.
- `e2e/check.sh iphone`, `emulator` or `containers` runs the whole cycle on real
  simulated phones, with a small app and backend made for it. GitHub can do this
  too: open **Actions**, choose **Real phones**, then **Run workflow**. It uses
  your GitHub minutes, and Mac minutes cost about ten times more than Linux ones.
