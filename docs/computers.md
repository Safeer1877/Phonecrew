# Control your phones from another computer

Your Mac runs the phones at full power, and you use them from a Windows, Linux or Mac
laptop. The laptop needs no Xcode and no Android Studio, and it can be old and slow:
all the work stays on the Mac. This guide says Mac, but the phones can also be on a
Linux computer.

## Join a laptop

1. **On the Mac,** open Phonecrew 1.3.0 or newer, go to **Computers**, and switch on
   **Control these phones from another computer**. If macOS asks whether Phonecrew
   may accept incoming connections, press **Allow**.
2. Press **Add a computer**. You see a code of 16 letters and numbers.
3. **On the laptop,** open Phonecrew and type the code. A laptop that is a Mac first shows its
   own phones: press **Control them from here** at the bottom, or
   **Control another computer** on its **Computers** page.
4. **On the Mac,** press **Allow**.

The laptop now shows the Mac's page. From then on it finds the Mac by itself, also after
a restart.

| Laptop | Get Phonecrew |
| --- | --- |
| Windows 10 or 11 | [Phonecrew-1.4.0-windows.zip](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.4.0-windows.zip). Take **Phonecrew.exe** out of the zip file and open it. The first time, Windows says that it protected your PC, because Phonecrew is not signed with a paid certificate: press **More info**, then **Run anyway**. |
| Mac | The [same app](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.4.0.dmg) as on the Mac with the phones. If macOS asks whether it may find devices on your network, allow it. |
| Linux | [Phonecrew-1.4.0-linux.tar.gz](https://github.com/Safeer1877/Phonecrew/raw/downloads/Phonecrew-1.4.0-linux.tar.gz) for Intel and AMD processors. Unpack it, and run `./phonecrew`. It keeps its files in the folder where you run it. |

## What to expect

- **Same network.** Both computers have to be in the same network, such as your Wi-Fi, or
  in the same VPN. With a VPN, choose it under the code. Without one, the laptop can't
  reach the Mac from another place yet.
- **The Mac has to be awake.** Phonecrew keeps it awake while a laptop is
  connected, but a closed lid can still put it to sleep. The page on the laptop then says
  that the Mac can't be reached, and goes on by itself once it is back.
- **One computer at a time.** When a second laptop comes, it is told who controls the
  phones, and can take over. One reason is Apple's licenses, which don't let several
  computers use a Mac's simulators over a network at the same time.
- **Files.** Send your app from the laptop on the **App** page: drop the file there, or
  press **Send a file**. You can also type where it is on the Mac, or choose one that
  Xcode built.
- **Slow networks.** For browser phones, Phonecrew sends as many pictures as the network
  carries, with less detail while something moves, and a sharp one as soon as it
  rests. iPhones and Android phones are sent as video, which adjusts itself too.
- **AI apps** on the laptop can use the phones as well: take the command from **Connect AI**
  on the laptop.
- **Quit** on the laptop closes only the laptop's Phonecrew. The phones go on.

## Is it safe?

- It is off until you switch it on. Then the Mac listens on port 8701, or on one of
  the seven after it if that is taken.
- A laptop gets in only with a code that you made and after you pressed **Allow**.
  A code works once, for ten minutes, and is void after five wrong tries.
- Everything between the two is encrypted with TLS 1.3. Each computer has a key of its own, and they
  remember each other's. Somebody in between can neither read along nor pretend to be
  the other computer. There is no server in the middle, and nobody else is told.
- A laptop that you allow can do nearly everything on the page: use the phones, change
  the setup, and see the logins in it. So allow only computers that you trust. It can't see
  the Mac's screen, let others in, or close Phonecrew on the Mac.
- **Remove**, next to its name on the **Computers** page, cuts a laptop off at once, even in
  the middle of something.

## When it doesn't work

| What you see | What to do |
| --- | --- |
| **Nothing answers at …** | Are both in the same Wi-Fi? Guest networks and many offices keep computers apart: use a VPN there. On the Mac, look at **System Settings, Network, Firewall**: it must not block Phonecrew. |
| **… can't be reached** | Wake the Mac, open Phonecrew on it, and look whether **Computers** is still switched on. If the Mac is in another network now, press **Stop controlling it** and join with a new code. |
| **That code no longer works** | It was used, or ten minutes are over. Make a new one. |
| **Versions that don't fit together** | Update Phonecrew on both computers. |

## What is proven so far

| | |
| --- | --- |
| Joining, controlling, taking over, removing, cable pulled out | Tested with several Phonecrews on one Linux computer in the cloud, and by the automatic tests. |
| The Windows program | Tested in Wine, a stand-in for Windows: it joins, shows phones live, notices when the other computer is gone, and passes on an AI's commands. **Not tried on a real Windows computer yet.** |
| A real Mac with real iPhones or Android phones | **Not tried yet.** |
| Two computers in one Wi-Fi | **Not tried yet.** |

Live pictures of a browser phone that scrolls without a pause, with simulated networks:

| Network | Pictures a second | Behind what the phone shows |
| --- | --- | --- |
| None, on the same computer | 60 | 40 ms |
| 200 Mbit/s, 5 ms there and back | 60 | 48 ms |
| 20 Mbit/s, 10 ms | 57 | about 100 to 140 ms, with half the detail while it moves |
| 50 Mbit/s, 150 ms | 41 | 184 ms |
