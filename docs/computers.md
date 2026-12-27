# Phonecrew on several computers

There are two things that a second computer can do, and they go together:

- **Run phones for you.** Join a Mac, a Windows PC, a Linux computer or a cloud
  server, and your phones spread over all of them. You use them on one page, as if they
  were all here. A Mac brings the iPhones, the others bring Android and browser phones.
- **Control the phones from there.** Sit at a light laptop, and use the phones of
  a stronger computer.

Each computer needs only Phonecrew. What else its phones need, Phonecrew gets by itself:
the Android tools from Google, and a browser. You don't need Android Studio. Only Xcode, for
iPhones, comes from the App Store.

| Computer | Get Phonecrew | What it can run |
| --- | --- | --- |
| Windows 10 or 11, Intel or AMD | [Phonecrew-1.5.0-windows.zip](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.0-windows.zip). Take **Phonecrew.exe** out of the zip file and open it. The first time, Windows says that it protected your PC, because Phonecrew is not signed with a paid certificate: press **More info**, then **Run anyway**. | Android phones, browser phones |
| Mac with Apple silicon, macOS 15 or newer | [Phonecrew-1.5.0.dmg](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.0.dmg). If macOS asks whether it may find devices on your network, allow it. | iPhones, Android phones, browser phones |
| Linux, Intel or AMD | [Phonecrew-1.5.0-linux.tar.gz](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.0-linux.tar.gz). Unpack it, and run `./phonecrew`. | Android phones, browser phones |
| Linux, ARM | [Phonecrew-1.5.0-linux-arm64.tar.gz](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.5.0-linux-arm64.tar.gz) | Browser phones. Google makes no Android emulator for it. |

Android phones need a processor that can run virtual machines, and that switched on. Most
computers can. Many cloud servers can't: look for one with *nested virtualization* or
*bare metal*. Phonecrew says on the **Computers** page what a computer lacks.

## Join a computer that runs phones

1. **On the computer that you work at,** open **Computers**, press **Add a computer** and then
   **Show a code**. You see 16 letters and numbers.
2. **On the other computer,** open Phonecrew, choose **Run phones for another computer**,
   and type the code.
3. **Back on yours,** press **Allow**.

If the other computer can't reach yours, for example because it is a server in the cloud, turn
it round: let that one show a code, and type it on yours under **Add a computer**, **The other
computer shows a code**. Then the yes is said on the other one.

**On a server without a screen,** this command shows a code and waits:

```sh
./phonecrew lend
```

Browsers refuse to run for the user root. So make an ordinary user first, and unpack Phonecrew as
that one:

```sh
sudo useradd -m -s /bin/bash -G kvm phones && sudo -iu phones
```

`./phonecrew check` says which phones the server can run and what it lacks, `./phonecrew get android`
and `./phonecrew get browser` fetch it. On Ubuntu 23.10 and newer, browser phones need Google Chrome
[as a package](https://www.google.com/chrome/).

If a router or the cloud passes connections on, name the address that the server has on
the internet, and let port 8701 through: `./phonecrew lend --address 203.0.113.7`. If the
server can reach your computer, it can also use your code: `./phonecrew lend CODE`. To let it
say yes by itself, for example when a script starts it, add `--yes`: then whoever has the code
gets in. After the first time, `./phonecrew lend` alone goes on where it was.

## Where the phones run

- **New phones** go where there is most room, by free memory and processor, and only to
  computers that can run that kind.
- **A phone stays** on the computer where it first started, because its app and its
  sign-ins are on that disk.
- **You can choose:** on the **Team** page, **Runs on** sends a group to one computer. Its phones
  then start there as new ones. The old ones stay on the other disk, switched off, in case you
  change your mind.
- **The way to your backend** always goes through your computer, with the address of each phone. A
  backend on your own computer, such as `localhost:3000`, works for phones everywhere.
- **Your app** is sent once to each computer that needs it.

## The control room

The **Computers** page shows for each one how many phones are on, how busy its
processor is, how much memory and disk are free, how far away it is, and what is wrong, with
what to do about it. A number beside **Computers** in the side bar counts the problems, so you see
them from everywhere.

- **Take a break:** a computer gets no new phones. Those that are on stay on.
- **Remove:** its phones are switched off, and it no longer works for you.
- **When a computer can't be reached,** its phones show **Away**. They go on there, and come
  back by themselves, also into a crew that does the same as the phone in your hand. The other
  phones don't notice.
- **Updates:** put the same version on all of them. If two don't fit together, the page says so.

## Control the phones from a laptop

1. **On the computer with the phones,** open **Computers**, press **Add a computer** and then
   **Show a code**.
2. **On the laptop,** open Phonecrew, choose **Control another computer**, and type the code.
3. **On the computer with the phones,** press **Allow**.

The laptop now shows the page of the other computer, also with the phones that run on further
ones. It finds it by itself from then on, also after a restart.

- **One laptop at a time.** When a second one comes, it is told who controls the
  phones, and can take over. One reason is Apple's licenses, which don't let several
  computers use a Mac's simulators over a network at the same time.
- **Files.** Send your app from the laptop on the **App** page: drop the file there, or
  press **Send a file**.
- **AI apps** on the laptop can use the phones as well: take the command from **Connect AI**
  on the laptop.
- **Quit** on the laptop closes only the laptop's Phonecrew. The phones go on.

## What to expect

- **The computers have to reach each other,** in the same network, in the same VPN, or because one
  of them has an address on the internet. It is enough if one can reach the other. Two
  computers that are both behind a router in different places need a VPN.
- **They have to be awake.** Phonecrew keeps them awake while they work for each other, but a
  closed lid can still put a laptop to sleep.
- **Slow networks.** For browser phones, Phonecrew sends as many pictures as the network
  carries, with less detail while something moves, and a sharp one as soon as it
  rests. iPhones and Android phones are sent as video, which adjusts itself too.

## Is it safe?

- Nothing can come in until you switch it on or make a code. Then Phonecrew listens on port 8701,
  or on one of the seven after it if that is taken.
- A computer gets in only with a code and after a person pressed **Allow**.
  A code works once, for ten minutes, and is void after five wrong tries.
- Everything between two computers is encrypted with TLS 1.3. Each has a key of its own, and they
  remember each other's. Somebody in between can neither read along nor pretend to be
  the other computer. There is no server in the middle, and nobody else is told.
- **Say yes only to computers that you trust, on both sides.**
  - One that controls your phones can do nearly everything on the page: use the phones,
    change the setup, and see the logins in it. It can't see your screen, let others in, or
    close Phonecrew on your computer.
  - One that runs phones for you gets your app and what is typed on those phones, logins
    included.
  - One that you run phones for decides what the phones on your computer do. Through a browser
    phone it could also read files that you can read.
- **Remove**, or **Stop running phones for it** on the other side, cuts a computer off at once,
  even in the middle of something.

## When it doesn't work

| What you see | What to do |
| --- | --- |
| **Nothing answers at …** | Are both in the same Wi-Fi? Guest networks and many offices keep computers apart: use a VPN there. Look at the firewall of the computer that shows the code: it must let Phonecrew accept connections. |
| **… can't be reached** | Wake that computer and open Phonecrew on it. If it is in another network now, remove it and join it with a new code. |
| **That code no longer works** | It was used, or ten minutes are over. Make a new one. |
| **They don't fit together** | Put the newest version on both. |
| **No computer called … is joined** | A group is set to a computer that is gone. Choose another one under **Runs on** on the **Team** page. |

## What is proven so far

[Every feature, and how it was tried](proven.md) has the whole list. In short: all of it works
between four Phonecrews on one Linux computer in the cloud, with real browser phones, and
in the automatic tests. **Not tried yet:** two real computers in one Wi-Fi, a real Windows
computer, and iPhones or Android phones on another computer.

Live pictures of a browser phone that scrolls without a pause, with simulated networks:

| Network | Pictures a second | Behind what the phone shows |
| --- | --- | --- |
| None, on the same computer | 60 | 40 ms |
| 200 Mbit/s, 5 ms there and back | 60 | 48 ms |
| 20 Mbit/s, 10 ms | 57 | about 100 to 140 ms, with half the detail while it moves |
| 50 Mbit/s, 150 ms | 41 | 184 ms |
