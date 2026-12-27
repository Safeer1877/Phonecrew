# What is proven, feature by feature

This list says how each part of Phonecrew 1.4.1 was tried. "Works" in one column says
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
| Android: start | **Fails** with emulator 37.1.11, newer ones not tried | | Works |
| Android: everything else | Not tried | | Works |
| Google sign-in and push messages | Not tried | | Not tried |
| Browser phones: start and use | Works, 10 at once | Works, 30 at once | |
| Browser phones: following | Fell behind in 1.2.0, not tried since | Works, 12 at once | |
| Browser phones: accounts stay | Not tried | Works, 30 at once | |
| Ready-made checks, recording, scripts, routines | Not tried | Works | Works |
| Checks in about 35 languages | Not tried | Works in 12 of them, with a small test website | A few words of others |
| Sign-in of many kinds: cookie notice, introduction, slow page, two pages, frame, code by message | Not tried | Works with 12 small test websites | Works |
| Apps made with Flutter | Not tried | Not tried | |
| A phone that closes by itself takes part again after **Start** | Not tried | Works | Works |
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
| Another computer controls the phones | Not tried | Works on one computer, the Windows program in Wine | Works |

Something in the "Not tried" cells that you did try? What you saw, with the log from the
**Activity** page, is worth a lot here.
