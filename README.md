<img src="logo.png" width="72" alt="The Phonecrew logo">

# Download Phonecrew 1.5.2

| For | File | You need |
| --- | --- | --- |
| **Windows** | **[Phonecrew-1.5.2-windows.zip](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.2-windows.zip)** (41 MB) | Windows 10 or 11, Intel or AMD |
| **Mac** | **[Phonecrew-1.5.2.dmg](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.2.dmg)** (83 MB) | Apple silicon (M1 or newer) and macOS 15 or newer |
| **Linux** | **[Phonecrew-1.5.2-linux.tar.gz](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.2-linux.tar.gz)** (41 MB) | An Intel or AMD processor |
| **Linux on ARM** | **[Phonecrew-1.5.2-linux-arm64.tar.gz](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.2-linux-arm64.tar.gz)** (40 MB) | An ARM processor. Browser phones only |

Windows and Linux run Android phones and browser phones themselves. iPhones need a
Mac, because Apple allows them only there. You can
[join several computers](https://github.com/Safeer1877/Phonecrew/blob/main/docs/computers.md)
and use all their phones on one page.

**Not tried yet:** a real Windows computer, version 1.5.2 on a Mac, and two real
computers over a network. So far 1.5.2 was tested on Linux in the cloud, and the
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
| Phonecrew-1.5.2-linux-arm64.tar.gz | `a5b2064f930c65d80c3b092760a603473bfeb8c22e1e5e73b0c673423c99e841` |
| Phonecrew-1.5.2-linux.tar.gz | `071af6c53d44307bb914363c0f334bc3e38a55179f80d88b62a03d98ef87b707` |
| Phonecrew-1.5.2-windows.zip | `f4c65f25c3578a5db797f51fa15f8f357363a92688301290af6bbbe1a2a2aefa` |
| Phonecrew-1.5.2.dmg | `9d76d823684f09b27f64c1d30c9138c5834b62d7568ec0f3f6324b63e7486b10` |

The code is in the [main branch](https://github.com/Safeer1877/Phonecrew).
