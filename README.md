<img src="logo.png" width="72" alt="The Phonecrew logo">

# Download Phonecrew 1.5.0

| For | File | You need |
| --- | --- | --- |
| **Windows** | **[Phonecrew-1.5.0-windows.zip](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.0-windows.zip)** (41 MB) | Windows 10 or 11, Intel or AMD |
| **Mac** | **[Phonecrew-1.5.0.dmg](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.0.dmg)** (83 MB) | Apple silicon (M1 or newer) and macOS 15 or newer |
| **Linux** | **[Phonecrew-1.5.0-linux.tar.gz](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.0-linux.tar.gz)** (41 MB) | An Intel or AMD processor |
| **Linux on ARM** | **[Phonecrew-1.5.0-linux-arm64.tar.gz](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.0-linux-arm64.tar.gz)** (40 MB) | An ARM processor. Browser phones only |

Windows and Linux run Android phones and browser phones themselves. iPhones need a
Mac, because Apple allows them only there. You can
[join several computers](https://github.com/Safeer1877/Phonecrew/blob/main/docs/computers.md)
and use all their phones on one page.

**Not tried yet:** a real Windows computer, version 1.5.0 on a Mac, and two real
computers over a network. So far 1.5.0 was tested on Linux in the cloud, and the
Windows program in a stand-in for Windows, without phones.
[What is proven](https://github.com/Safeer1877/Phonecrew/blob/main/docs/proven.md)
says it for every feature.

## Windows

1. Take **Phonecrew.exe** out of the zip file, for example onto your desktop.
2. Open it. It appears in your browser.

The first time, Windows says that it protected your PC, because the program is not
signed with a paid certificate. Press **More info**, then **Run anyway**.

## Mac

1. Open the downloaded file and drag Phonecrew onto the **Applications** folder.
2. Open Phonecrew from Applications. It appears in your browser.

The first time, the Mac says it could not verify Phonecrew, because the app is
not signed with a paid Apple developer account. Press **Done**, open **System
Settings, Privacy & Security**, scroll down and press **Open Anyway** next to
Phonecrew.

## Linux

Unpack the file, and run `./phonecrew` in Terminal.

## Check the files

Run `shasum -a 256` and the file's name in Terminal, or `Get-FileHash` and the
file's name in PowerShell on Windows. It should show:

| File | SHA-256 |
| --- | --- |
| Phonecrew-1.5.0-linux-arm64.tar.gz | `fdd8605e4b21d96392526b2b8044f1d6bd14ee7634bd14cb94d81ddac063b8fa` |
| Phonecrew-1.5.0-linux.tar.gz | `8161c23a4e308e5c3f3ce8ade6cb150f54855c5dbb65fdf7abf5c0345bf0480f` |
| Phonecrew-1.5.0-windows.zip | `2bef872a28727aa5ebf3e0251715d8225fe85e663709b77280b80908c44c3d83` |
| Phonecrew-1.5.0.dmg | `f25305ef93f2be461043f93a6fe0192c3246ebb1700b82af002b08a406c025cd` |
| Phonecrew-1.4.1-linux.tar.gz | `cde0b26c21af80a4c01458a29a8affc3619d4184bee169af90bf0d7f82328bae` |
| Phonecrew-1.4.1-windows.zip | `77611bb5bb110093122e4cfc432545300d6f12c6427def026496fe27c4fc5d9e` |
| Phonecrew-1.4.1.dmg | `72d9346caa174993f457b51a49e339f37075ae6835b2252e0e691e6a2346ce88` |
| Phonecrew-1.4.0-linux.tar.gz | `c65fd44108acadd8e913718e8dbf1b73931e776fa105ff3e055171836fa643d4` |
| Phonecrew-1.4.0-windows.zip | `2786862da90176b4d37bff85d506998aa8b35d298d06703f51fbca4f648acd75` |
| Phonecrew-1.4.0.dmg | `babb3ddf717c9337c18e5cde0ae6dd7cc355437778c66ebaa0d2ef7afc18ec44` |
| Phonecrew-1.3.0-linux.tar.gz | `1319272c1ecd565f02cd7394cbb17d1b3fde283127624a7b88530b833b0c9cd3` |
| Phonecrew-1.3.0-windows.zip | `18eacebe4bec144527c0f31383d99eea2154eda2068ff0a26fe51ec3d1b0e0a1` |
| Phonecrew-1.3.0.dmg | `56914d758caaa3c4f30c6002a0525e895f0ed325beca2f6578aa07d6ee6aded0` |
| Phonecrew-1.2.2.dmg | `a8b10f99a6ace79856d76ffb39ff6b4ea27d397574e52c24c6f04d1973f2efa3` |
| Phonecrew-1.1.0.dmg | `aa302bd8e149ea4e74fcbe6ac4a56b9fb2eee42f33c0df2e6535fb5a0ce0ba80` |

## Older versions for the Mac

If 1.5.0 gives you trouble, quit Phonecrew, and drag
[Phonecrew 1.4.1](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.4.1.dmg),
[1.4.0](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.4.0.dmg),
[1.3.0](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.3.0.dmg)
or [1.2.2](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.2.2.dmg)
onto Applications. Your setup stays as it is.

[Phonecrew 1.1.0](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.1.0.dmg)
is there too. Before you go back to that one, go back in **Settings** to a setup from
before the update if you added browser phones or complete iPhones, because 1.1.0 doesn't
know those.

The code is in the [main branch](https://github.com/Safeer1877/Phonecrew).
