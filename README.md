<img src="logo.png" width="72" alt="The Phonecrew logo">

# Download Phonecrew 1.4.1

| For | File | You need |
| --- | --- | --- |
| **Mac** | **[Phonecrew-1.4.1.dmg](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.4.1.dmg)** (82 MB) | Apple silicon (M1 or newer) and macOS 15 or newer |
| **Windows** | **[Phonecrew-1.4.1-windows.zip](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.4.1-windows.zip)** (9 MB) | Windows 10 or 11 |
| **Linux** | **[Phonecrew-1.4.1-linux.tar.gz](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.4.1-linux.tar.gz)** (9 MB) | An Intel or AMD processor |

On Windows, Phonecrew runs no phones itself: it controls those of your Mac.
[Control your phones from another computer](https://github.com/Safeer1877/Phonecrew/blob/main/docs/computers.md)
shows how to join the two. That part is tested in the cloud only, not on a real
Windows computer or Mac yet.

## Mac

1. Open the downloaded file and drag Phonecrew onto the **Applications** folder.
2. Open Phonecrew from Applications. It appears in your browser.

The first time, the Mac says it could not verify Phonecrew, because the app is
not signed with a paid Apple developer account. Press **Done**, open **System
Settings, Privacy & Security**, scroll down and press **Open Anyway** next to
Phonecrew.

## Windows

1. Take **Phonecrew.exe** out of the zip file, for example onto your desktop.
2. Open it. It appears in your browser.

The first time, Windows says that it protected your PC, because the program is not
signed with a paid certificate. Press **More info**, then **Run anyway**.

## Linux

Unpack the file, and run `./phonecrew` in Terminal.

## Check the files

Run `shasum -a 256` and the file's name in Terminal, or `Get-FileHash` and the
file's name in PowerShell on Windows. It should show:

| File | SHA-256 |
| --- | --- |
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

If 1.4.1 gives you trouble, quit Phonecrew, and drag
[Phonecrew 1.4.0](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.4.0.dmg),
[1.3.0](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.3.0.dmg)
or [1.2.2](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.2.2.dmg)
onto Applications. Your setup stays as it is.

[Phonecrew 1.1.0](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.1.0.dmg)
is there too. Before you go back to that one, go back in **Settings** to a setup from
before the update if you added browser phones or complete iPhones, because 1.1.0 doesn't
know those.

The code is in the [main branch](https://github.com/Safeer1877/Phonecrew).
