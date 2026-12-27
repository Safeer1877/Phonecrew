<img src="logo.png" width="72" alt="The Phonecrew logo">

# Download Phonecrew 1.5.1

| For | File | You need |
| --- | --- | --- |
| **Windows** | **[Phonecrew-1.5.1-windows.zip](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.1-windows.zip)** (41 MB) | Windows 10 or 11, Intel or AMD |
| **Mac** | **[Phonecrew-1.5.1.dmg](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.1.dmg)** (83 MB) | Apple silicon (M1 or newer) and macOS 15 or newer |
| **Linux** | **[Phonecrew-1.5.1-linux.tar.gz](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.1-linux.tar.gz)** (41 MB) | An Intel or AMD processor |
| **Linux on ARM** | **[Phonecrew-1.5.1-linux-arm64.tar.gz](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.1-linux-arm64.tar.gz)** (40 MB) | An ARM processor. Browser phones only |

Windows and Linux run Android phones and browser phones themselves. iPhones need a
Mac, because Apple allows them only there. You can
[join several computers](https://github.com/Safeer1877/Phonecrew/blob/main/docs/computers.md)
and use all their phones on one page.

**Not tried yet:** a real Windows computer, version 1.5.1 on a Mac, and two real
computers over a network. So far 1.5.1 was tested on Linux in the cloud, and the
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
| Phonecrew-1.5.1-linux-arm64.tar.gz | `6764dab30c7f265b56417a724cb5ce1f8a4cb778ab2ae427923d76909bcd4063` |
| Phonecrew-1.5.1-linux.tar.gz | `c1a92c0af18933de787cf4571e8dd43c151ece24b9520c3d0791a6c028db629f` |
| Phonecrew-1.5.1-windows.zip | `df7380a06da5677cf3a9b5bfb0f9aca232c0117a73a02a49806684bb6d5e72df` |
| Phonecrew-1.5.1.dmg | `794523eb3499dbf270b51f1b1154cd8a2e5d85581f4ca531ace6fec2fc28974e` |
| Phonecrew-1.5.0-linux-arm64.tar.gz | `fdd8605e4b21d96392526b2b8044f1d6bd14ee7634bd14cb94d81ddac063b8fa` |
| Phonecrew-1.5.0-linux.tar.gz | `8161c23a4e308e5c3f3ce8ade6cb150f54855c5dbb65fdf7abf5c0345bf0480f` |
| Phonecrew-1.5.0-windows.zip | `2bef872a28727aa5ebf3e0251715d8225fe85e663709b77280b80908c44c3d83` |
| Phonecrew-1.5.0.dmg | `f25305ef93f2be461043f93a6fe0192c3246ebb1700b82af002b08a406c025cd` |

The code is in the [main branch](https://github.com/Safeer1877/Phonecrew).
