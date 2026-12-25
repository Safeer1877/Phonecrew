# Phonecrew

Run many light iPhone and Android simulators on one Mac, and control them all
from a page in your browser. Each phone has its own role, login and IP address.

**[Download for Mac](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.0.2.dmg)**
(version 1.0.2, 82 MB, needs Apple silicon and macOS 15 or newer)

![Demo: one guard's phone is used by hand while three others copy it, then all 15 phones play their own script](docs/images/demo.gif)

> The demo and the pictures show the real Phonecrew page with a made-up staff app
> on **stand-ins for phones**, not on real simulators. They show how it works, not
> how fast it is. See [what is proven](#what-is-proven-so-far).

## What you can do

- **Use one phone, and let others copy it.** Each phone types its own login.
- **Play scripts** on all phones, one group, or each group its own.
- **Build scripts without code,** from steps such as *tap* and *type the password*.
- **Give each phone its own IP address,** which your test backend sees.
- **Test with Google services** on Android phones: sign-in, push and maps.
- **Let an AI use the phones:** Claude, ChatGPT or another one ([guide](docs/ai.md)).

## Start

1. Open the downloaded file and drag Phonecrew onto the **Applications** folder.
2. Open Phonecrew. The first time, the Mac says it could not verify it, because
   it is not signed with a paid Apple developer account. Press **Done**, then
   go to **System Settings, Privacy & Security** and press **Open Anyway**.
3. The page opens in your browser. Choose how many iPhones and Android phones
   you want, and press **Start**. The first start takes a few minutes.

The page then shows the next step: add your app, then logins, then a script.
Each can wait. If something is missing on your Mac, it says what, and where to
get it:

- **iPhones** come from Apple's Xcode, free in the App Store.
- **Android phones** with Google services are light copies of one phone from
  Android Studio, also free. Make it once in its **Device Manager**, with a
  **Google APIs** system image. The original is not changed.

Your app needs a small change to use separate IP addresses, and iPhones need a
simulator build. [Prepare your app](docs/your-app.md) explains both.

## A look around

### Phones

Click a phone to use it by hand. Choose who copies your touches at the top: here,
all guards signed in and clocked in together, each as someone else. Different
groups can do different things at the same time, and each job has its own **Stop**.

![The Phones page with one guard's phone open and the other guards copying it](docs/images/phones.png)

### Scripts

Build a script once, try it on one phone, and play it on all of them.

![The script builder with seven steps that sign in and clock in](docs/images/scripts.png)

### Setup

Make a group for each role, choose its kind of phone and script, and paste its
logins from a list.

![The setup of a group of four guards, each with a login](docs/images/setup.png)

A routine plays scripts in order: supervisors confirm the team, then everyone
starts work, then managers approve the hours.

![A routine with three steps for five groups](docs/images/routine.png)

### Speed test and Connect AI

**Speed test** adds phones one by one and measures how many stay smooth on your
Mac. **Connect AI** shows what to copy into Claude, ChatGPT or another AI app.

## If something goes wrong

- **"Your Mac is low on memory":** close apps you don't need, such as browser
  windows with many tabs, and press **Start** again. **Start anyway** skips the
  check, but the whole Mac may become slow.
- **A phone fails:** the reason is in red under the phone. The arrow at the bottom
  left opens the full log.
- **To free disk space:** press **Delete all phones and masters** at the end of
  the **Setup** tab. Your own simulators and Android Studio phones are never
  touched. Reports of old runs are in `Phonecrew/.phonecrew/reports`; delete them
  when you like.
- **To update,** drag the newer Phonecrew onto Applications and open it. Your
  setup is kept.
- **To remove it,** delete all phones as above, press **Quit**, and delete
  Phonecrew, the **Phonecrew** folder in your home folder, and
  `~/Library/Application Support/Phonecrew`.

## Your data

Your setup, logins, scripts and reports stay on your Mac, in the folder
**Phonecrew** in your home folder. The logins are readable only by you. The page
works only on this Mac, and only with a secret key in its address. Nothing runs
in the background after you press **Quit** with the phones switched off.

Use test accounts. Reports can contain what was typed, passwords included, and
an AI that you connect sees what is on the screens.

## How it stays light

- **Phones are copies.** The first iPhone and the first Android phone are
  prepared once: unneeded services and apps are switched off, animations too.
  The other phones share its files.
- **No windows.** Phones draw nothing on your desk. Small pictures are taken only
  while you look at the page, and full video runs only for the phone you open.
- **Waiting costs little.** Android keeps the processor busy even when nobody uses
  it, so an Android phone with Google services falls asleep after 3 minutes
  without use, and wakes when you open it or run something on it. While it sleeps
  it gets no push messages. Change this under **Setup, More options**.
- **It protects your Mac.** Phones start a few at a time. Before each one it
  checks the memory, and it adds none when less than 20% is free or macOS says it
  is about to run out.

Measured by GitHub's test computers, which are weaker than a 2021 MacBook Pro, the Android ones with Android 14:

| | New phone, before | Copy |
| --- | --- | --- |
| iPhone, start | 27 s | about 12 s |
| iPhone, disk | 390 MB | 120 to 170 MB |
| Android, start | 58 s | 4 to 9 s, once the master is made |
| Android, memory | 3.4 GB | 0.75 GB at first, 1.1 to 1.3 GB after a few minutes |
| Android, disk | | one master of about 2 GB for all, plus each copy's own changes |

## What is proven so far

| | |
| --- | --- |
| **On a real Mac** | Version 1.0.1 installed and its page opened. No phone has started there yet: a memory check was too strict, which 1.0.2 fixes. |
| **iPhones** | An earlier version passed a full test with 3 real simulators: copies, live screen, copied touches, scripts and AI control. |
| **Android** | Shared memory, fast starts and sleep were measured on a real emulator on Linux. The finished program has not passed its full emulator test, and copies have not run on a Mac. |
| **10 to 15 phones** | Tried only with stand-ins. Never more than 3 real phones at once so far. |
| **Not tried yet** | Signing in with a Google account, and ChatGPT. |

Phones that wait cost little, but phones that all work at the same moment share
one processor, so expect fewer smooth ones then. The **Speed test** gives the
number for your Mac.

## More

- [Prepare your app](docs/your-app.md): builds, separate IP addresses, signing in
- [Let an AI use the phones](docs/ai.md)
- [Phonecrew in Terminal](docs/terminal.md), and [all settings](fleet.example.yaml)
- [Android phones as containers](docs/android-containers.md), without Google services

## Build it yourself

Download this repository (**Code, Download ZIP**), unpack it, and open
**`Start Phonecrew.command`**. It downloads about 250 MB of tools, builds the
program, and keeps everything, your setup too, inside that folder.
`release/build.sh` makes the `.dmg` on a Linux computer.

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
