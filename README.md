<p align="center">
  <img src="docs/images/banner.png" alt="Phonecrew. A whole crew of test phones on one page.">
</p>

<p align="center">
  Test your app the way a whole team uses it. Phonecrew runs many iPhones, Android phones<br>
  and browser phones at once, each with its own role, login and IP address, and you control<br>
  them all from one page. On one computer, or on many.
</p>

<table align="center">
<tr>
<td align="center" width="33%"><a href="https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.2-windows.zip"><img src="docs/images/download-windows.png" width="250" alt="Download for Windows"></a></td>
<td align="center" width="33%"><a href="https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.2.dmg"><img src="docs/images/download-mac.png" width="250" alt="Download for Mac"></a></td>
<td align="center" width="33%"><a href="https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.2-linux.tar.gz"><img src="docs/images/download-linux.png" width="250" alt="Download for Linux"></a></td>
</tr>
<tr>
<td valign="top">Runs Android phones and browser phones.</td>
<td valign="top">Runs iPhones, Android phones and browser phones.</td>
<td valign="top">Runs Android phones and browser phones, also on a server without a screen.</td>
</tr>
<tr>
<td valign="top"><sub>Windows 10 or 11, Intel or AMD processor. 41 MB</sub></td>
<td valign="top"><sub>Apple silicon (M1 or newer), macOS 15 or newer. 83 MB</sub></td>
<td valign="top"><sub>Intel or AMD processor. 41 MB. For ARM, <a href="https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.2-linux-arm64.tar.gz">there is another file</a>, for browser phones only.</sub></td>
</tr>
</table>

<p align="center">
  <sub>Version 1.5.2, free, under the <a href="#license">Apache License 2.0</a>. <a href="https://github.com/Safeer1877/Phonecrew/tree/downloads#check-the-files">Check a download</a><br>
  <a href="https://phonecrew.vercel.app"><b>phonecrew.vercel.app</b></a></sub>
</p>

<p align="center">
  <a href="#see-it-work">See it work</a> &nbsp;&nbsp;&nbsp;
  <a href="#get-started">Get started</a> &nbsp;&nbsp;&nbsp;
  <a href="#many-computers-one-control-room">Many computers</a> &nbsp;&nbsp;&nbsp;
  <a href="#ask-an-ai-to-do-it">Use it with AI</a> &nbsp;&nbsp;&nbsp;
  <a href="#what-is-proven-so-far">What is proven</a> &nbsp;&nbsp;&nbsp;
  <a href="#guides">Guides</a> &nbsp;&nbsp;&nbsp;
  <a href="#help-ideas-and-contributing">Contribute</a>
</p>

<br>

<p align="center">
  <a href="https://phonecrew.vercel.app/films/demo.mp4"><img src="docs/images/demo.webp" alt="Demo film: one swipe moves 12 phones, each with its own account of a made-up photo app. Five of them are chosen, and one post goes out on all five. Then there are 30 phones, which swipe together, and at the end 42"></a><br>
  <sub><b><a href="https://phonecrew.vercel.app/films/demo.mp4">Watch it in full quality</a></b> (45 seconds, with click sounds)<br>
  Phonecrew 1.5.0 with browser phones on one cloud computer. It was filmed in slow motion and waiting was cut,<br>
  so it doesn't show the real speed. Some small labels are hidden, and the photo app and its accounts are made up.</sub>
</p>

> [!NOTE]
> **What was tried on real computers so far:** iPhones and browser phones on a Mac. Everything else
> ran on computers in the cloud, and on Windows no phone has run yet.
> [What is proven so far](#what-is-proven-so-far) says exactly what was tried, and where.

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
Four checks are ready to run. For your own, do it once on a phone and save it, or put steps in order.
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
Your test backend sees a different address for every phone, after a small change in your app's test build.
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

1. **Install.**
   - **Windows:** [download the zip file](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.2-windows.zip), and take **Phonecrew.exe** out of it.
   - **Mac:** [download the app](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.2.dmg), open the file, and drag Phonecrew onto the
     **Applications** folder.
   - **Linux:** [download the archive](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.2-linux.tar.gz), unpack it, and run `./phonecrew`.
     There is one for [ARM computers](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.2-linux-arm64.tar.gz) too.
2. **Open.** Phonecrew appears in your browser.
3. **Start.** Choose how many phones you want, and press **Start**. The first start takes a few
   minutes. Then the page leads you to the next step: your app, your logins, your first
   script.

> [!IMPORTANT]
> Phonecrew is not signed with paid Apple or Microsoft certificates, so your computer warns
> you the first time. **On Windows,** press **More info**, then **Run anyway**. **On a Mac,**
> press **Done**, then go to **System Settings, Privacy & Security** and press **Open Anyway**.

**What runs where**

| Phones | Windows | Linux | Mac | What they need |
| --- | --- | --- | --- | --- |
| Android phones | Yes | Yes | Yes | Nothing to install. Phonecrew fetches Google's tools when you accept Google's terms, a download of about 2 GB. If you have Android Studio, it uses that. The processor must be able to run virtual machines, which most can. |
| Browser phones | Yes | Yes | Yes | A browser such as Google Chrome. If there is none, Phonecrew fetches one. They are for web apps only: a browser in the size of a phone, light and quick to start. **They are not real phones**, so test on the other kinds too. |
| iPhones | | | Yes | Apple's Xcode, free in the App Store. Apple allows them only on a Mac. Join one, and you can use its iPhones from Windows and Linux. |

**Yes** says what Phonecrew is built for. What has really run so far, and on which computer, is under
[What is proven so far](#what-is-proven-so-far).

Computers with an ARM processor: a Mac runs all three, Linux only browser phones, and there is no
Phonecrew for Windows on ARM.

iPhones and Android phones are simulators by Apple and Google, not devices in your hand.
Give Phonecrew your app as a file, or the address of a website, which opens in Safari on
iPhones and in Chrome on Android phones. iPhones need a simulator build of your app: App
Store downloads can't run on them. Your app also needs a small change to use separate IP
addresses. [Prepare your app](docs/your-app.md) explains both.

## See it work

The films below show the real Phonecrew page with a made-up staff app on 12 browser phones,
on a cloud computer. Only the pointer and the line of text below were added, and waiting
was cut. They don't show how fast iPhones or Android phones are.

### One phone moves them all

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/follow-dark.gif">
  <img src="docs/images/follow-light.gif" alt="Demo: three guards are chosen, and one of them is used by hand. The other two sign in with their own logins, clock in and open the same shift">
</picture>

Drag over the phones you want, then use one of them. The
others look for the same button on their own screens, wait for it, and scroll to the
same place. Browser phones ask the page itself, so they are at the same spot a moment
later. A phone that can't keep up, for example because something popped up on it, turns red and says
why. **Help it** opens it while the others wait, **Tap again** repeats a tap that got
lost, and **Catch up** repeats what you did since the app or link was opened.

The same button may lead a supervisor to another page than a guard. Such a phone shows
**Own screen**, and goes on with you.

### Test without writing code

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/record-dark.gif">
  <img src="docs/images/record-light.gif" alt="Demo: a script is recorded on one phone, saved as four steps, and played on all 12 phones. 11 pass, and the one with a wrong password fails">
</picture>

- **Record:** press **Record a script** on an open phone, use it, and save. Every
  other phone can then do the same with its own login.
- **Build:** put steps in order, and try them on one phone first.
- **Routines** play scripts in order: supervisors confirm the team, everyone starts
  work, then managers approve the hours.
- **Set times** run a check, script or routine by itself on the days you choose,
  while Phonecrew is open. It keeps your computer awake for them, and can open by itself
  when you log in.

### See what happened on every phone

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/results-dark.gif">
  <img src="docs/images/results-light.gif" alt="Demo: the ready-made check Explore the app runs on 12 phones. The result lists every phone, with a picture of each step and the reason why one failed">
</picture>

Four checks are ready to run: does the app open, can everyone sign in, are they still
signed in, and a walk through the app that leaves alone what sounds like sending, paying,
deleting or signing out. They know the words of about 35 languages, 12 of which were tried,
close cookie notices, and get past an introduction to the sign-in.

Each run says which phones passed, which failed and why, with a picture of every
step. You can run only the failed ones again. The last 100 runs are kept, and a run can
be saved as one file to send to your team.

### A map of your app

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/map-dark.gif">
  <img src="docs/images/map-light.gif" alt="Demo: the same run as a map of the screens in the app, with arrows from what was pressed to the screen that came. Then only the way of the managers is shown">
</picture>

The same run as a map: every screen that was found, and what was pressed to get from
one to the next. Look at everyone's way, or at that of one role or phone.

### Set up your team

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/team-dark.gif">
  <img src="docs/images/team-light.gif" alt="Demo: a new group is added, its kind of phone is chosen, its logins are pasted from a list, and its two phones appear on the Phones page">
</picture>

Make a group for each role on the **Team** page, choose the kind of phone, and paste
its logins from a list. iPhones run **light**, with only what one app needs, or
**complete**, with all the services of Apple's simulator. The **+** and **−** next to a group on
the Phones page add and remove phones, also while the others are in use.

### Make it yours

White or black, or like your computer. The side bar folds away with **⌘B**, **⌘K** finds
any phone, script or page, and the **View** button sets the size of the phones and
what stands under them. On Windows and Linux, press **Ctrl** instead of **⌘**.

## Many computers, one control room

When one computer is too small, add more: a PC under the desk, a colleague's laptop, a
server in the cloud, a Mac for the iPhones. Their phones appear on your page as if they
were all on yours, and do the same as the phone in your hand.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/computers-dark.gif">
  <img src="docs/images/computers-light.gif" alt="Demo: a second computer joins with a code and a press on Allow. The phones that were off start, spread over both computers, and the Computers page shows how busy each one is">
</picture>

<sub>In this film, the second computer is another Phonecrew on the same cloud computer.</sub>

1. On your computer, open **Computers**, press **Add a computer** and **Show a code**.
2. On the other one, open Phonecrew, choose **Run phones for another computer**, and type
   the code. A server without a screen does it with `phonecrew lend`.
3. On yours, press **Allow**.

New phones go where there is most room. **Computers** shows how many phones each one runs, how busy
it is, and what is wrong. When a computer goes away, its phones wait, and come back with
it. You can also **control** a strong computer from a light laptop, in the same way.

Everything between them is encrypted, with no server in the middle. They only have to reach
each other: in one network, in a VPN, or because one has an address on the internet.
[Phonecrew on several computers](docs/computers.md) tells more, also what is not tried yet.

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
| **iPhones** | ✅&nbsp;Works | Five run together on that Mac, each new one ready in 18 seconds. With all five in use at the same moment, the picture follows a finger in 79 ms, at 45 pictures a second. That took 64% of the processor, and 53% of the memory stayed free. Measured with version 1.0.2. |
| **Browser phones** | ✅&nbsp;Works | 30 at the same time on a cloud computer with 4 cores and 16 GB of memory: started in 21 seconds, all signed in within 5 seconds after that. For the film at the top, 42 were on at once on a computer of that size, which says nothing about their speed. 10 ran together on the MacBook Pro, with 53% of its memory free. |
| **One phone moves them all** | 🟡&nbsp;Partly | Browser phones: 11 of five different roles followed a twelfth through a made-up staff app, and were with it a third of a second after most taps, on a cloud computer with 4 cores. Not confirmed on real iPhones since it was rebuilt in version 1.1.0. |
| **Checks, recording, results, map** | 🟡&nbsp;Partly | Work on 12 browser phones with that app. Not tried on real iPhones or Android phones yet. |
| **Staying signed in** | 🟡&nbsp;Partly | Browser phones: 30 were still signed in after being switched off and on. iPhones and Android phones keep their storage too, but this is not confirmed on a Mac yet. |
| **Android on a Mac** | 🟡&nbsp;Not&nbsp;yet | On that Mac, Google's emulator 37.1.11 freezes while starting. Google lists a fix for freezes at the start in 37.3.10, which has not been tried there yet. |
| **10 to 15 phones** | 🟡&nbsp;Not&nbsp;yet | Never more than 5 real iPhones at once, and none with Android. |
| **Linux** | 🟡&nbsp;Partly | Browser phones work on a cloud computer. A real Android 14 phone works there too: Phonecrew fetched Google's tools, prepared the phone, started it, and installed and opened an app, without Android Studio. That computer can't run virtual machines, so it took half an hour, needed longer time limits, and says nothing about the speed. |
| **Windows** | 🟡&nbsp;Not&nbsp;yet | The program starts and shows its page in Wine, a stand-in for Windows. Nobody has tried it on a real Windows computer yet. |
| **Many computers** | 🟡&nbsp;Partly | Four Phonecrews on one cloud computer worked together. Seven phones on three of them did the same, and were level after about 0.3 seconds. Not tried between real computers, over Wi-Fi or a VPN. |
| **Google sign-in, ChatGPT** | 🟡&nbsp;Not&nbsp;yet | Built, but nobody has tried them. |

[Every feature, and how it was tried](docs/proven.md) has the whole list.

How many phones stay smooth depends on your computers and your app. The **Speed test** tab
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
- **It protects your computer.** Phones start a few at a time. Before each one it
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
| Android (`android.fresh: true`), start | 58 s | 4 to 9 s, once the master is made |
| Android (`android.fresh: true`), memory | 3.4 GB | 0.75 GB at first, 1.1 to 1.3 GB after a few minutes |
| Android (`android.fresh: true`), disk | | one master of about 2 GB for all, plus each copy's own changes |

Persistent Android phones (the default, when `android.fresh` is off) cold-boot from their own copy-on-write disk rather than restoring the saved running master.

</details>

## Good to know

<details>
<summary><b>The computer is low on memory</b></summary>
<br>

Close apps you don't need, such as browser windows with many tabs, and press **Start** again. **Start anyway** skips the check, but the whole computer may become slow. Or add another computer.

</details>

<details>
<summary><b>A phone fails</b></summary>
<br>

The reason is in red under the phone. The **Activity** tab shows what each job did, and copies the full log.
If the reason doesn't help you, [report it](#help-ideas-and-contributing).

</details>

<details>
<summary><b>Android phones don't start</b></summary>
<br>

First look at **Settings, What phones need**: it says what is missing on this computer, and
updates Google's **Android Emulator**. Older ones can freeze while they start. When the emulator still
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

Your setup, logins, scripts and reports stay on your computer, in the folder
**Phonecrew** in your home folder. The logins are readable only by you.
Phones keep their apps, accounts and data when you switch them off, quit, restart
the computer or update Phonecrew. Before a change that would make a phone new, Phonecrew
asks you. The page
works only on this computer, and only with a secret key in its address, unless you let
another computer in on the **Computers** page. Nothing runs
in the background after you press **Quit** with the phones switched off.

**Settings** keeps the earlier setups, so you can go back to one.

Use test accounts. Reports and pictures can contain what was typed, passwords included, and
an AI that you connect sees what is on the screens.

</details>

<details>
<summary><b>Update, free disk space, or remove Phonecrew</b></summary>
<br>

- **To update,** press **Quit**, put the newer Phonecrew in the place of the old one, and
  open it. Your setup is kept. Update joined computers too.
- **To free disk space,** press **Delete all phones** at the end of
  **Settings**. Your own simulators and Android Studio phones are never touched.
  Logs of old runs are in `Phonecrew/.phonecrew/reports`; delete them when you
  like. Of the results with pictures, in `runs` next to it, only the last 100 stay.
- **To remove it,** delete all phones as above, press **Quit**, and delete Phonecrew,
  the **Phonecrew** folder in your home folder, and the folder with its tools:
  `~/Library/Application Support/Phonecrew` on a Mac, `%LOCALAPPDATA%\Phonecrew` on
  Windows, `~/.local/share/phonecrew` on Linux.

</details>

## Guides

| Guide | What is in it |
| --- | --- |
| [Prepare your app](docs/your-app.md) | Builds, separate IP addresses, signing in |
| [Let an AI use the phones](docs/ai.md) | Claude, Codex and ChatGPT, and what an AI can do |
| [Phonecrew on several computers](docs/computers.md) | Join PCs, Macs and servers, or control them from a laptop |
| [Phonecrew in Terminal](docs/terminal.md) | Every command, and what scripts can use |
| [All settings](docs/examples/fleet.example.yaml) | The setup file, with an explanation of each line |
| [Android containers](docs/android-containers.md) | Android phones without Google services |

## Help, ideas and contributing

| You want to | Go here |
| --- | --- |
| Report a bug, or ask for help | [Report a problem](https://github.com/Safeer1877/Phonecrew/issues/new?template=problem.yml) |
| Suggest something | [Share an idea](https://github.com/Safeer1877/Phonecrew/issues/new?template=idea.yml) |
| Say what worked or didn't on your computer | [Tell what you tried](https://github.com/Safeer1877/Phonecrew/issues/new?template=tried.yml). No code needed, and most useful now: real Windows computers, Android phones, and two computers over a network. |
| Change the program, the guides or the website | [How to contribute](CONTRIBUTING.md): build it, test it, and send a pull request. |
| Report a security problem | [Privately, not as an issue](SECURITY.md) |

## Built on

Phonecrew is one Go program that ties good free tools together: Apple's simulator
slimmed by [SimSlim](https://github.com/MobAI-App/simslim), Google's emulator,
[redroid](https://github.com/remote-android/redroid-doc) containers,
[zoes-device](https://github.com/mingo023/zoes-device) and Meta's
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
