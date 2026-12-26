# Phonecrew in Terminal

Everything also works without the page. `alias phonecrew="$PWD/.phonecrew/tools/phonecrew"`
saves typing; `phonecrew help` lists all commands. With the Mac app, the program
is `/Applications/Phonecrew.app/Contents/MacOS/phonecrew`, and it uses the setup in
your Phonecrew folder.

```sh
phonecrew plan                        # who is who; starts nothing
phonecrew up                          # start phones, install the app
phonecrew run shift-day               # a routine, step by step
phonecrew run --only guards --flow flows/other.yaml
phonecrew do open myapp://inbox       # the same action on every phone
phonecrew speed                       # how many phones stay smooth?
phonecrew down                        # switch off
```

The page and Terminal share one file, `fleet.yaml`.
[`fleet.example.yaml`](../fleet.example.yaml) shows what more it can do. Scripts are
[Maestro](https://docs.maestro.dev) files and can use `${USERNAME}`,
`${PASSWORD}`, `${ROLE}`, `${GROUP}`, `${PHONE}`, `${PHONE_INDEX}`, `${PHONE_IP}`,
`${APP_ID}`, `${BACKEND_URL}`, and anything under a group's `env`.

A text in a script means the whole text of a button or field, in capitals or not. For
a part of it, write `.*part.*`.

Results with pictures and the map are made for runs from the page or by an AI, not
for `phonecrew run`, which prints how each phone did and keeps the logs.

Android phones without Google services can also run as
[containers](android-containers.md).
