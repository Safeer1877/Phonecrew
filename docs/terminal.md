# Phonecrew in Terminal

Everything also works without the page. `alias phonecrew="$PWD/.phonecrew/tools/phonecrew"`
saves typing; `phonecrew help` lists all commands. The program itself is

- on a Mac, `/Applications/Phonecrew.app/Contents/MacOS/phonecrew`,
- on Windows, `Phonecrew.exe`,
- on Linux, `phonecrew` in the folder that you unpacked.

It uses the `fleet.yaml` in the folder where you are, or else the one in your Phonecrew
folder. `-f` names another one.

Windows doesn't wait for programs that have a window. Write `start /wait Phonecrew.exe` in place
of `phonecrew` in the Command Prompt when a command should end before the next one starts, or when
it asks you something.

```sh
phonecrew check                       # is everything there?
phonecrew get android                 # fetch Google's Android tools, no Android Studio needed
phonecrew plan                        # who is who; starts nothing
phonecrew up                          # start phones, install the app
phonecrew run shift-day               # a routine, step by step
phonecrew run --only guards --flow flows/other.yaml
phonecrew do open myapp://inbox       # the same action on every phone
phonecrew relay                       # keep the way to your backend open while you use phones by hand
phonecrew speed                       # how many phones stay smooth?
phonecrew status                      # which phones are on, and on which computer
phonecrew down                        # switch off
```

The page and Terminal share one file, `fleet.yaml`.
[`fleet.example.yaml`](examples/fleet.example.yaml) shows what more it can do. Scripts are
[Maestro](https://docs.maestro.dev) files and can use `${USERNAME}`,
`${PASSWORD}`, `${ROLE}`, `${GROUP}`, `${PHONE}`, `${PHONE_INDEX}`, `${PHONE_IP}`,
`${APP_ID}`, `${BACKEND_URL}`, and anything under a group's `env`.

A text in a script means the whole text of a button or field, in capitals or not. For
a part of it, write `.*part.*`.

A run ends with one line for each phone, and with an error when one failed, so a
build server can use it too. The pictures of every step and the map are on the page
under Results. When the page is open, it does the work, and Terminal shows how it goes.

## Several computers

A computer without a screen, for example a server, runs phones for another Phonecrew with

```sh
phonecrew lend                        # show a code, wait, and ask before it says yes
phonecrew lend ABCD-EFGH-JKMN-PQRS    # or use the code that the other one shows
phonecrew lend --address 203.0.113.7  # behind a router or in a cloud: its address on the internet
phonecrew lend --yes                  # say yes to whoever has the code, for scripts
```

It keeps going until you stop it with Ctrl C, and goes on by itself the next time. All
the commands above work over the joined computers as they do on the page. When Phonecrew isn't
open, they wait up to 12 seconds for the others to connect.
[Phonecrew on several computers](computers.md) has the rest.

Android phones without Google services can also run as
[containers](android-containers.md).
