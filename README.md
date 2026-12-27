<p align="center">
  <img src="docs/images/banner.png" alt="Phonecrew. A whole crew of test phones on one Mac.">
</p>

<p align="center">
  Run many light iPhone and Android simulators at the same time, each with its own
  role, login and IP address, and control them all from a page in your browser.
</p>

<p align="center">
  <a href="https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.4.1.dmg"><img src="docs/images/download.png" width="260" alt="Download for Mac"></a>
</p>

<p align="center">
  <sub>Version 1.4.1, 82 MB. Needs a Mac with Apple silicon and macOS 15 or newer.<br>
  On a Windows or Linux laptop you can <a href="#use-it-from-another-computer">control the phones of your Mac</a>.</sub>
</p>

<p align="center">
  <a href="#get-started">Get started</a> &nbsp;&nbsp;&nbsp;
  <a href="#a-look-around">A look around</a> &nbsp;&nbsp;&nbsp;
  <a href="#ask-an-ai-to-do-it">Use it with AI</a> &nbsp;&nbsp;&nbsp;
  <a href="#what-is-proven-so-far">What is proven</a> &nbsp;&nbsp;&nbsp;
  <a href="#guides">Guides</a>
</p>

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/demo-dark.gif">
  <img src="docs/images/demo-light.gif" alt="Demo: some guards are chosen, one phone is used by hand while the others do the same, and then a check runs on all 12 phones and shows its result">
</picture>

<p align="center">
  <sub>The real Phonecrew page with a made-up staff app on 12 browser phones. Browser phones are real
  browsers in the size of a phone, not simulators. The demo doesn't show how fast simulators are.</sub>
</p>

## Why Phonecrew

An app for a whole team is hard to test on one phone. The guard clocks in, the
supervisor confirms, the manager approves, and each of them needs their own phone,
login and place. Phonecrew puts the whole team on your screen.

<table>
<tr>
<td width="33%" valign="top">
<img src="docs/images/icon-copy.svg" width="46" alt=""><br><br>
<b>Use one, move many</b><br>
Tap on one phone, and the others press the same button on their own screens. Each one types its own login.
</td>
<td width="33%" valign="top">
<img src="docs/images/icon-script.svg" width="46" alt=""><br><br>
<b>Tests without code</b><br>
Four checks are ready to run. For your own, do it once on a phone and press <b>Save</b>, or put steps in order.
</td>
<td width="33%" valign="top">
<img src="docs/images/icon-groups.svg" width="46" alt=""><br><br>
<b>Every role at once</b><br>
Guards, cleaners and managers each do their own job at the same time, by hand or every day at a set time.
</td>
</tr>
<tr>
<td width="33%" valign="top">
<img src="docs/images/icon-ip.svg" width="46" alt=""><br><br>
<b>An IP for each phone</b><br>
Your test backend sees a different address for every phone.
</td>
<td width="33%" valign="top">
<img src="docs/images/icon-google.svg" width="46" alt=""><br><br>
<b>Google services</b><br>
Android phones come with them, for sign-in, push messages and maps.
</td>
<td width="33%" valign="top">
<img src="docs/images/icon-ai.svg" width="46" alt=""><br><br>
<b>Ready for AI</b><br>
Claude, ChatGPT and other AI apps can start, watch and use the phones.
</td>
</tr>
</table>

## Get started

1. **Install.** [Download Phonecrew](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.4.1.dmg), open the file, and drag Phonecrew onto
   the **Applications** folder.
2. **Open.** Phonecrew appears in your browser.
3. **Start.** Choose how many iPhones and Android phones you want, and press
   **Start**. The first start takes a few minutes. Then the page leads you to the
   next step: your app, your logins, your first script.

> [!IMPORTANT]
> The first time, your Mac says it could not verify Phonecrew, because it is not
> signed with a paid Apple developer account. Press **Done**, then go to **System
> Settings, Privacy & Security** and press **Open Anyway**.

**What you need for the phones**

| Phones | Where they come from |
| --- | --- |
| iPhones | Apple's Xcode, free in the App Store. |
| Browser phones | Google Chrome, which most Macs have. They are for web apps only: a browser in the size of a phone, light and quick to start. **They are not real phones**, so test on the other kinds too. |
| Android phones | One phone from Android Studio, also free. Make it once in its **Device Manager**, with a **Google APIs** system image, and keep the **Android Emulator** at version 37.3.10 or newer. Phonecrew makes light copies and leaves the original as it is. |

Give Phonecrew your app as a file, or the address of a website, which opens in Safari on
iPhones and in Chrome on Android phones. Your app needs a small change to use separate
IP addresses, and iPhones need a simulator build. [Prepare your app](docs/your-app.md)
explains both.

## A look around

### One phone moves them all

Drag over the phones you want, then use one of them. The others look for the same
button on their own screens, wait for it, and scroll to the same place. Browser phones
ask the page itself, so they are at the same spot a moment later. A phone that
can't keep up, for example because something popped up on it, turns red and says
why. **Help it** opens it while the others wait, **Tap again** repeats a tap that got
lost, and **Catch up** repeats what you did since the app or link was opened.

The same button may lead a supervisor to another page than a guard. Such a phone shows
**Own screen**, and goes on with you.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/phones-dark.png">
  <img src="docs/images/phones-light.png" alt="The Phones page. One guard is used by hand, and two other guards do the same">
</picture>

### Test without writing code

- **Ready-made checks:** does the app open, can everyone sign in, are they still
  signed in, and a walk through the whole app that leaves alone what sounds like
  sending, paying, deleting or signing out. They understand apps in about 35
  languages, close cookie notices, and get past an introduction to the sign-in.
- **Record:** press **Record a script** on an open phone, use it, and save. Every
  other phone can then do the same with its own login.
- **Build:** put steps in order, and try them on one phone first.
- **Routines** play scripts in order: supervisors confirm the team, everyone starts
  work, then managers approve the hours.
- **Set times** run a check, script or routine by itself on the days you choose,
  while Phonecrew is open. It keeps your Mac awake for them, and can open by itself
  when you log in.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/scripts-dark.png">
  <img src="docs/images/scripts-light.png" alt="The Tests page with the ready-made checks and a recorded script of three steps">
</picture>

### See what happened on every phone

Each run says which phones passed, which failed and why, with a picture of every
step. The last 100 runs are kept, and a run can be saved as one file to send to
your team.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/results-dark.png">
  <img src="docs/images/results-light.png" alt="The result of a check on 12 phones. 11 passed, and one failed because its password is wrong">
</picture>

### A map of your app

The same run as a map: every screen that was found, and what was pressed to get from
one to the next. Look at everyone's way, or at that of one role or phone.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/map-dark.png">
  <img src="docs/images/map-light.png" alt="The map of the app, with eight screens and arrows between them">
</picture>

### Set up your team

Make a group for each role on the **Team** page, choose the kind of phone, and paste
its logins from a list. iPhones run **light**, with only what one app needs, or
**complete**, with all of Apple's services. The **+** and **−** next to a group on
the Phones page add and remove phones.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/setup-dark.png">
  <img src="docs/images/setup-light.png" alt="The setup of a group of four guards, each with a login">
</picture>

### Make it yours

White or black, or like your Mac. The side bar folds away with **⌘B**, **⌘K** finds
any phone, script or page, and the **View** button sets the size of the phones and
what stands under them.

## Use it from another computer

Let the Mac do the work, and use its phones from a Windows, Linux or Mac laptop in the
same network or VPN. The laptop needs no Xcode and no Android Studio, only Phonecrew.

1. On the Mac, go to **Computers**, switch it on, and press **Add a computer**.
2. Open Phonecrew on the laptop, and type the code that the Mac shows.
3. On the Mac, press **Allow**.

**Get it for [Windows](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.4.1-windows.zip) or [Linux](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.4.1-linux.tar.gz)**, about 8 MB each. A Mac laptop uses the same app
as the Mac. [Control your phones from another computer](docs/computers.md) tells what to
expect, how it is protected, and what is not tried yet.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/computers-dark.png">
  <img src="docs/images/computers-light.png" alt="The Computers page with the code for a laptop, and a laptop that is connected">
</picture>

## Ask an AI to do it

Connect Claude, Codex, ChatGPT or another AI app with the commands from the
**Connect AI** tab, and ask in your own words:

> *"Start the guards, sign all of them in and clock in. Then check that the
> supervisor sees the whole team."*

The AI never sees the passwords. It can switch phones off, but not delete them.
[Let an AI use the phones](docs/ai.md) has the steps.

## What is proven so far

| | Status | |
| --- | --- | --- |
| **Install on a Mac** | ✅&nbsp;Works | Installed and opened on a 2021 MacBook Pro. |
| **iPhones** | ✅&nbsp;Works | Five run together on that Mac, each new one ready in 18 seconds. With all five in use at the same moment, the picture follows a finger in 79 ms, at 45 pictures a second. That took 64% of the processor, and 53% of the memory stayed free. |
| **Browser phones** | ✅&nbsp;Works | 30 at the same time on a cloud computer with 4 cores and 16 GB of memory: started in 21 seconds, all signed in within 5 seconds after that. 10 ran together on the MacBook Pro, with 53% of its memory free. |
| **One phone moves them all** | 🟡&nbsp;Partly | Browser phones: 11 of five different roles followed a twelfth through a made-up staff app, and were with it a third of a second after most taps, on a cloud computer with 4 cores. Not confirmed on real iPhones since it was rebuilt in version 1.1.0. |
| **Checks, recording, results, map** | 🟡&nbsp;Partly | Work on 12 browser phones with that app. Not tried on real iPhones or Android phones yet. |
| **Staying signed in** | 🟡&nbsp;Partly | Browser phones: 30 were still signed in after being switched off and on. iPhones and Android phones keep their storage too, but this is not confirmed on a Mac yet. |
| **Android** | 🟡&nbsp;Not&nbsp;yet | On that Mac, Google's emulator 37.1.11 freezes while starting. Google lists a fix for freezes at the start in 37.3.10, which has not been tried there yet. |
| **10 to 15 phones** | 🟡&nbsp;Not&nbsp;yet | Never more than 5 real iPhones at once, and none with Android. |
| **From another computer** | 🟡&nbsp;Not&nbsp;yet | Works between Phonecrews on one cloud computer, and the Windows program works in Wine, a stand-in for Windows. Not tried on a real Windows computer, over Wi-Fi, or with a real Mac. |
| **Google sign-in, ChatGPT** | 🟡&nbsp;Not&nbsp;yet | Built, but nobody has tried them. |

[Every feature, and how it was tried](docs/proven.md) has the whole list.

How many phones stay smooth depends on your Mac and your app. The **Speed test** tab
adds them one by one and tells you. Phones that wait cost little, but phones that all
work at the same moment share one processor.

## How it stays light

- **Phones are copies.** The first iPhone and the first Android phone are
  prepared once: unneeded services and apps are switched off, animations too.
  The other phones share its files.
- **No windows.** Phones draw nothing on your desk. Small pictures are taken only
  while you look at the page, and full video runs only for the phone you open.
- **Waiting costs little.** Android keeps the processor busy even when nobody uses
  it, so an Android phone with Google services falls asleep after 3 minutes
  without use, and wakes when you open it or run something on it. While it sleeps
  it gets no push messages. Change this in **Settings**.
- **It protects your Mac.** Phones start a few at a time. Before each one it
  checks the memory, and it adds none when less than 20% is free or macOS says it
  is about to run out.

<details>
<summary><b>Measured numbers</b></summary>
<br>

Measured by GitHub's test computers, which are weaker than a 2021 MacBook Pro, the Android ones with Android 14:

| | New phone, before | Copy |
| --- | --- | --- |
| iPhone, start | 27 s | about 12 s |
| iPhone, disk | 390 MB | 120 to 170 MB |
| Android, start | 58 s | 4 to 9 s, once the master is made |
| Android, memory | 3.4 GB | 0.75 GB at first, 1.1 to 1.3 GB after a few minutes |
| Android, disk | | one master of about 2 GB for all, plus each copy's own changes |

</details>

## Good to know

<details>
<summary><b>Your Mac is low on memory</b></summary>
<br>

Close apps you don't need, such as browser windows with many tabs, and press **Start** again. **Start anyway** skips the check, but the whole Mac may become slow.

</details>

<details>
<summary><b>A phone fails</b></summary>
<br>

The reason is in red under the phone. The **Activity** tab shows what each job did, and copies the full log.

</details>

<details>
<summary><b>Android phones don't start</b></summary>
<br>

First update the **Android Emulator** in Android Studio, under **Settings, Android
SDK, SDK Tools**. Older ones can freeze while they start. When the emulator still
closes, Phonecrew tries up to six ways to start it, the last one just like Android
Studio does it, and remembers the one that works. That can take several minutes, once.
If none works, **Activity** shows where the emulator hangs.

</details>

<details>
<summary><b>A phone falls behind the others</b></summary>
<br>

A phone that is only slow comes back by itself. For one that shows something else,
**Activity** names a picture of both screens side by side.

Before iPhones start, Phonecrew turns off autocorrection and the offer to save
passwords, and gives your app its permissions, so fewer questions pop up. It also
answers the usual questions, such as the one about notifications, in about 30
languages. When you answer one yourself on the phone in your hand, the others answer it
the same way. For anything else, press **Help it**, close it by hand, and go back to
all phones with one press.

**Catch up** does everything again since the app or link was opened, so use it with
test data only: a message that was sent is sent once more. A switch that already stands
as it does on your phone is left alone.

</details>

<details>
<summary><b>Where your data is</b></summary>
<br>

Your setup, logins, scripts and reports stay on your Mac, in the folder
**Phonecrew** in your home folder. The logins are readable only by you.
Phones keep their apps, accounts and data when you switch them off, quit, restart
the Mac or update Phonecrew. Before a change that would make a phone new, Phonecrew
asks you. The page
works only on this Mac, and only with a secret key in its address, unless you let
another computer in on the **Computers** page. Nothing runs
in the background after you press **Quit** with the phones switched off.

**Settings** keeps the earlier setups, so you can go back to one.

Use test accounts. Reports and pictures can contain what was typed, passwords included, and
an AI that you connect sees what is on the screens.

</details>

<details>
<summary><b>Update, free disk space, or remove Phonecrew</b></summary>
<br>

- **To update,** drag the newer Phonecrew onto Applications and open it. Your setup
  is kept.
- **To free disk space,** press **Delete all phones** at the end of
  **Settings**. Your own simulators and Android Studio phones are never touched.
  Logs of old runs are in `Phonecrew/.phonecrew/reports`; delete them when you
  like. Of the results with pictures, in `runs` next to it, only the last 100 stay.
- **To remove it,** delete all phones as above, press **Quit**, and delete Phonecrew,
  the **Phonecrew** folder in your home folder, and
  `~/Library/Application Support/Phonecrew`.

</details>

## Guides

| Guide | What is in it |
| --- | --- |
| [Prepare your app](docs/your-app.md) | Builds, separate IP addresses, signing in |
| [Let an AI use the phones](docs/ai.md) | Claude, Codex and ChatGPT, and what an AI can do |
| [Control your phones from another computer](docs/computers.md) | A Windows, Linux or Mac laptop as the control room of your Mac |
| [Phonecrew in Terminal](docs/terminal.md) | Every command, and what scripts can use |
| [All settings](fleet.example.yaml) | The setup file, with an explanation of each line |
| [Android containers](docs/android-containers.md) | Android phones without Google services |

<details>
<summary><b>Build it yourself</b></summary>
<br>

Download this repository (**Code, Download ZIP**), unpack it, and open
**`Start Phonecrew.command`**. It downloads about 250 MB of tools, builds the
program, and keeps everything, your setup too, inside that folder.
`release/build.sh` makes the `.dmg` on a Linux computer, and
`release/build-laptops.sh` the programs for Windows and Linux laptops.

</details>

<details>
<summary><b>Tests</b></summary>
<br>

- `go test -race ./...` checks the program's logic in about two minutes, with
  stand-ins for the phone tools. It runs on every push.
- `e2e/check.sh iphone`, `emulator` or `containers` runs the whole cycle on real
  simulated phones, with a small app and backend made for it. GitHub can do this
  too: open **Actions**, choose **Real phones**, then **Run workflow**. It uses
  your GitHub minutes, and Mac minutes cost about ten times more than Linux ones.

</details>

## Built on

Phonecrew is one Go program that ties good free tools together: Apple's simulator
slimmed by [SimSlim](https://github.com/MobAI-App/simslim), Google's emulator,
[redroid](https://github.com/remote-android/redroid-doc) containers,
[zoes-device](https://github.com/usezoes/zoes-device) and Meta's
[idb](https://github.com/facebook/idb) for live screens, and
[maestro-runner](https://github.com/devicelab-dev/maestro-runner) for scripts.

## License

Phonecrew is under the [Apache License 2.0](LICENSE). You may use, change, share and
sell it, also as part of your own product, as long as you keep the license and the
[notice](NOTICE). The license doesn't cover the Phonecrew name and logo as a brand for
your own version.

The tools it builds on keep their own licenses, which are in
[Third-party software](THIRD_PARTY_NOTICES.md). One part that comes with the download is
free but not open source: the helper apps by DeviceLab that play scripts on the phones.
They may be passed on only unchanged and together with maestro-runner.

<p align="center">
  <br>
  <img src="docs/images/logo.png" width="56" alt="The Phonecrew logo">
</p>
