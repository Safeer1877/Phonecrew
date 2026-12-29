# What is proven, feature by feature

This list says how each part of Phonecrew 1.5.2 was tried. "Works" in one column says
nothing about the others.

- **On a real Mac:** by its user, on a 2021 MacBook Pro with 32 GB of memory, with
  versions 1.0.2 to 1.2.0.
- **With real browsers:** in the cloud on Linux, with real Google Chrome phones and a
  made-up staff app. Browser phones are the same on a Mac, but the computer is not.
- **With stand-ins:** automatic tests in which small programs play the iPhones, the
  Android phones or Apple's and Google's tools. They find mistakes in Phonecrew, but
  can't show how a real phone behaves.

| | On a real Mac | With real browsers | With stand-ins |
| --- | --- | --- | --- |
| Install, open, first start | Works | | Works |
| iPhones: start, stop, live picture, touch | Works, 5 at once | | Works |
| iPhones: following the phone in your hand | Fell behind in 1.0.2, not tried since | | Works |
| iPhones: questions are answered, in about 30 languages | Not tried | | Works |
| iPhones: app and accounts stay after switching off | Not tried | | Works |
| Android: start | **Fails** with emulator 37.1.11, newer ones not tried | | Works (6-way ladder handles boot-hang timeouts, `originalConfigFor` fallback, and named strategies) |
| Android: everything else | Not tried | | Works |
| Google sign-in and push messages | Not tried | | Not tried |
| Browser phones: start and use | Works, 10 at once | Works, 30 at once. 42 were on for a film, their speed was not measured | |
| Browser phones: following | Fell behind in 1.2.0, not tried since | Works, 12 at once | |
| Browser phones: accounts stay | Not tried | Works, 30 at once | |
| Ready-made checks, recording, scripts, routines | Not tried | Works | Works |
| Checks in about 35 languages | Not tried | Works in 12 of them, with a small test website | A few words of others |
| Sign-in of many kinds: cookie notice, introduction, slow page, two pages, frame, code by message | Not tried | Works with 12 small test websites | Works |
| Apps made with Flutter | Not tried | Not tried | |
| A phone that closes by itself takes part again after **Start** | Not tried | Works | Works |
| More phones are added while the others are in use | Not tried | Works | Works |
| The backend is off: the reason is named | Not tried | Works | Works |
| A website instead of an app on iPhones and Android phones | Not tried | | Works |
| Results, map, one file for the team | Not tried | Works | Works |
| Set times | Not tried | Works | Works |
| Keeping the computer awake, opening at login | Not tried | | Works |
| An address for each phone | Not tried | Works | Works |
| Proxies, also with a password | Not tried | Works, with a proxy of our own | Works |
| Slow or cut network, place | Not tried | Works | Works |
| App files sent from the page | Not tried | Works | Works |
| Results in a terminal | Not tried | Works | Works |
| AI apps through MCP | Not tried | Works, with a test program in place of the AI | Works |
| ChatGPT through a tunnel | Not tried | Not tried | |
| Android tools fetched by Phonecrew, without Android Studio | Not tried | A real Android 14 with emulator 37.3.10 in the cloud: fetched, prepared, started | Works |
| A browser fetched by Phonecrew | Not tried | Works | Works |
| Session cookies, `Sec-Fetch-Site` / relay `Origin` checks, CDP allowlist, clipboard/download denial, link scheme/port filtering, password-field verification, secure-field redaction | Not tried | Works (web checks with real Chrome) | Works |

## On Windows and Linux

| | Tried in the cloud | Real computer of a user |
| --- | --- | --- |
| Linux: browser phones | Works | Not tried |
| Linux: Android phones | One real Android 14: start, start again, picture, install and open an app, press a button from the page. The moving live picture could not be seen, because the test browser there can't play it. With longer time limits, because that computer can't run virtual machines and is many times slower | Not tried |
| Linux on ARM | The program was built, but never started | Not tried |
| Windows: the program starts, shows its page and joins others | Works in Wine, a stand-in for Windows | Not tried |
| Windows: browser phones and Android phones | Not tried | Not tried |
| Windows: file windows, opening at login, keeping awake, switching on virtual machines | Not tried | Not tried |

## Over several computers

Tried with four Phonecrews on one Linux computer in the cloud, each with its own name, folder
and phones, and with real browser phones. So nothing here says how fast a real network is.

| | Status |
| --- | --- |
| Join with a code from either side, also on a server without a screen | Works |
| New phones go where there is room, a group set to one computer, a phone stays where it is | Works |
| Seven phones on three computers do the same together | Works, all level after about 0.3 seconds |
| Live picture of a phone two computers away | Works |
| Checks, scripts, results, status and pictures over all of them, on the page and in a terminal | Works |
| A computer goes away and comes back: its phones wait, and go on | Works |
| Take a break, go on, remove, delete its phones | Works |
| Control the phones from a laptop | Works on one computer, the Windows program in Wine |
| iPhones and Android phones on another computer | Works with stand-ins only |
| Two real computers, Wi-Fi, VPN, firewalls, a server over the internet | Not tried |

Something in the "Not tried" cells that you did try?
[Tell what you saw](https://github.com/Safeer1877/Phonecrew/issues/new?template=tried.yml), with the
log from the **Activity** page. It is worth a lot here.
