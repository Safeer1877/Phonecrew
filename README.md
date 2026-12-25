# phonecrew

Runs many light iPhone and Android simulators on one Mac, and lets you control
them from a page in your browser. Each phone has its own role, login and IP
address. Use one phone by hand, let others copy it, or play a script on all of
them, one group, or each group its own.

## Start

You need a Mac with Apple silicon (M1 or newer) and macOS 15 or newer.

1. Open the **`.dmg`** file and drag Phonecrew onto the **Applications**
   folder.
2. Open Phonecrew. The first time, the Mac says it could not verify it, because
   it is not signed with a paid Apple developer account. Press **Done**, then
   go to **System Settings, Privacy & Security** and press **Open Anyway**.
3. The page opens in your browser. Choose how many iPhones and Android phones
   you want, and press **Start**.

The page then shows the next step: add your app, then logins, then a script.
Each can wait. If something is missing on your Mac, it says what, and where to
get it:

- **iPhones** come from Apple's Xcode, free in the App Store.
- **Android phones** with Google services are light copies of one phone from
  Android Studio, also free. Make it once in its **Device Manager**, with a
  **Google APIs** system image. The original is not changed.

Your setup, logins, scripts and reports are in the folder **Phonecrew** in your
home folder. The helper tools (about 200 MB) unpack themselves into
`~/Library/Application Support/Phonecrew`. No password is needed, and nothing
runs in the background after you press **Quit** with the phones switched off.

**To update,** drag the newer Phonecrew onto Applications and open it. **To
remove it,** press **Delete all phones and masters** in the **Setup** tab, then
**Quit**, and delete Phonecrew and those two folders.

### From source instead

Download this repository (**Code, Download ZIP**), unpack it, and open
**`Start Phonecrew.command`**. It downloads about 250 MB of tools, builds the
program, and keeps everything, your setup too, inside that folder.
`release/build.sh` makes the `.dmg` on a Linux computer.

## The page

| Tab | What you do there |
| --- | --- |
| **Phones** | Start, watch and switch off phones. Click a screen to use it by hand, and choose which phones copy every touch. Each phone types its own login. |
| **Scripts** | Build scripts from steps such as *tap*, *type the password* and *check a text*, without code. |
| **Setup** | Your apps, backend, groups, logins and routines. |
| **Speed test** | Measures how many phones stay smooth on your Mac. |
| **Connect AI** | Lets Claude, ChatGPT or another AI use the phones ([guide](docs/ai.md)). |

Several things can go on at once on different phones: let the guards play a
script while you use a manager by hand. Each has its own **Stop**.

The page works only on this Mac, and only with a secret key in its address.

## How it stays light

- **Phones are copies.** The first iPhone and the first Android phone are
  prepared once: unneeded services and apps are switched off, animations too.
  The other phones share its files.
- **No windows.** Phones draw nothing on your desk. Small pictures are taken only
  while you look at the page, and full video runs only for the phone you open.
- **Waiting costs little.** The page asks nothing while nothing changes, and looks
  less often at screens where nothing moves. Android keeps the processor busy
  even when nobody uses it, so an Android phone with Google services falls asleep
  after 3 minutes without use, and wakes when you open it or run something on it.
  While it sleeps it gets no push messages. Change the minutes, or turn it off,
  under **Setup, More options**.
- **It protects your Mac.** Phones start a few at a time. Before each one it
  checks the free memory, and it adds none when less than 20% is left or macOS
  says memory is running out.

Measured by GitHub's test computers, which are weaker than a 2021 MacBook Pro, the Android ones with Android 14:

| | New phone, before | Copy |
| --- | --- | --- |
| iPhone, start | 27 s | about 12 s |
| iPhone, disk | 390 MB | 120 to 170 MB |
| Android, start | 58 s | 4 to 9 s, once the master is made |
| Android, memory | 3.4 GB | 0.75 GB at first, 1.1 to 1.3 GB after a few minutes |
| Android, disk | | one master of about 2 GB for all, plus each copy's own changes |

> **Not proven yet.** The iPhone side passed a full test on real simulators:
> copies, live screen, copied touches, scripts and AI control. For Android, shared
> memory and fast starts were measured on a real emulator, but the finished
> program has not passed its full emulator test yet, and Android copies have not
> run on a Mac at all. Sleep was measured on a real emulator, by hand: a sleeping
> phone used 0.5% of a processor and answered within 2 seconds. Version 1.0 itself
> has only run with stand-ins for the phones so far, and never with more than 3 real
> ones. The speed test shows how it does on your Mac.
>
> The `.dmg` was made and checked on Linux: its contents, its seal, and the first
> start with stand-ins for the phones. It has not been opened on a Mac yet.

**How many fit on your Mac?** Run the **Speed test**. It adds phones one by one,
drags a finger over one of them, and measures how fast the picture follows. It
stops before the Mac runs out of memory. Phones that wait cost little; phones
that all work at the same moment share the same processor, so expect fewer
smooth ones then.

**To free disk space:** press **Delete all phones and masters** at the end of
the **Setup** tab. Your own simulators and Android Studio phones are never
touched. Reports of old runs are in `.phonecrew/reports`; delete them when you
like.

## Your app

- **iPhone:** a simulator build, the `.app` from Xcode. Simulators can't run App
  Store downloads or `.ipa` files.
- **Android:** any APK that supports ARM phones, also a downloaded one. Android
  phones with Google services start fresh each time.

### Separate IPs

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
[`e2e`](e2e) are small working examples for both.

An app that you can't change, such as a downloaded one, still runs and can be
scripted, but its phones all show your Mac's own IP.

The relay also carries live connections (WebSockets), and adjusts redirects and
cookies so logins keep working. It can't change full addresses written inside
your backend's replies: an app that follows those leaves the relay.

**2. Your test backend must trust the header.** Accept it only together with a
secret, such as the `X-Relay-Key` header in the [example file](fleet.example.yaml).
**Never turn this on in production:** it lets the caller choose their own IP.

**Real public IPs** are needed only when something you don't control checks the
IP. Give the group one proxy per phone in the fleet file:

```yaml
proxies: [http://user:pass@proxy1.example:8080, http://user:pass@proxy2.example:8080]
```

### Signing in

Use test accounts, one per phone. For Google sign-in, use phones with Google
services. Google may block scripted sign-ins, so do the first sign-in by hand.

The logins are stored in `fleet.yaml` on your Mac, readable only by you. Reports
can contain what was typed, passwords included. Git ignores both.

## For Terminal

Everything also works without the page. `alias phonecrew="$PWD/.phonecrew/tools/phonecrew"`
saves typing; `phonecrew help` lists all commands. With the Mac app, the program
is `/Applications/Phonecrew.app/Contents/MacOS/phonecrew`, and it uses the setup in
your Phonecrew folder.

```sh
phonecrew plan                        # who is who; starts nothing
phonecrew up                          # start phones, install the app
phonecrew run shift-day               # a routine, step by step
phonecrew run --only guards --flow flows/other.yaml
phonecrew do open myapp://inbox       # the same action on every phone
phonecrew speed                       # how many phones stay smooth?
phonecrew down                        # switch off
```

The page and Terminal share one file, `fleet.yaml`.
[`fleet.example.yaml`](fleet.example.yaml) shows what more it can do. Scripts are
[Maestro](https://docs.maestro.dev) files and can use `${USERNAME}`,
`${PASSWORD}`, `${ROLE}`, `${GROUP}`, `${PHONE}`, `${PHONE_INDEX}`, `${PHONE_IP}`,
`${APP_ID}`, `${BACKEND_URL}`, and anything under a group's `env`.

Android phones without Google services can also run as
[containers](docs/android-containers.md).

## What it is built on

phonecrew is one Go program that ties good free tools together: Apple's simulator
slimmed by [SimSlim](https://github.com/MobAI-App/simslim), Google's emulator,
[redroid](https://github.com/remote-android/redroid-doc) containers,
[zoes-device](https://github.com/usezoes/zoes-device) and Meta's
[idb](https://github.com/facebook/idb) for live screens, and
[maestro-runner](https://github.com/devicelab-dev/maestro-runner) for scripts.

## Tests

- `go test -race ./...` checks the program's logic in under a minute, with
  stand-ins for the phone tools. It runs on every push.
- `e2e/check.sh iphone`, `emulator` or `containers` runs the whole cycle on real
  simulated phones, with a small app and backend made for it. GitHub can do this
  too: open **Actions**, choose **Real phones**, then **Run workflow**. It uses
  your GitHub minutes, and Mac minutes cost about ten times more than Linux ones.
