# Contribute to Phonecrew

Thank you for helping. You don't have to write code: a clear report about a bug, or about
what worked on a computer that nobody has tried yet, helps just as much.

## Report a bug, ask, or suggest

Look through the [open issues](https://github.com/Safeer1877/Phonecrew/issues) first. If yours is
not there, choose a form:

- **[Report a problem](https://github.com/Safeer1877/Phonecrew/issues/new?template=problem.yml)** when
  something doesn't work, or you are stuck.
- **[Share an idea](https://github.com/Safeer1877/Phonecrew/issues/new?template=idea.yml)** when
  something is missing.
- **[Tell what you tried](https://github.com/Safeer1877/Phonecrew/issues/new?template=tried.yml)** when
  you used Phonecrew on a computer, phone or network that is marked as not tried in
  [What is proven](docs/proven.md).

**Copy the full log** on the **Activity** page puts the log on your clipboard. Everybody can read an
issue, so take out names, addresses and logins before you paste it. The same goes for pictures.

**A security problem** doesn't belong in an issue. [SECURITY.md](SECURITY.md) says how to report it.

## Change something

A small fix can come straight as a pull request. Before a bigger change, open an issue and say what you
plan, so that you don't work for nothing.

1. [Fork the repository](https://github.com/Safeer1877/Phonecrew/fork), clone your copy, and make a branch.
2. Make the change, with a test when it changes what the program does.
3. Run the [checks](#before-you-send-it).
4. Open a pull request, and say what changes for the person who uses Phonecrew and how you tried it.

One pull request for one change is easiest to read.

### Build and start it

You need Git and [Go](https://go.dev/dl/) 1.27.1 or newer, and a browser such as Google Chrome. There is no
build step for the page: its files are plain JavaScript and CSS in `app/web`, and Go puts them into the program.

```sh
go build -o phonecrew ./app
./phonecrew page
```

On Windows, write `phonecrew.exe` for `phonecrew` in both lines, and start it with `.\phonecrew.exe page`.

This uses your own setup, in the folder `Phonecrew` of your home folder. To leave that alone while you
try things, name another one with `-f`, such as the example team: 12 browser phones with a made-up staff app. Start the app in one terminal and Phonecrew in another:

```sh
go run ./demo/app
```
```sh
./phonecrew page -f demo/fleet.yaml
```

Press **Start** on the page. One password in this team is wrong on purpose, to show a check that
fails. `./phonecrew down --erase -f demo/fleet.yaml` removes its phones again.

That is enough for browser phones. For the others:

- **iPhones and Android phones on a Mac:** open `Start Phonecrew.command` in place of
  `go build`. It also gets the tools that play scripts and show live iPhones.
- **Scripts on Android phones, on Windows and Linux:** `release/build-others.sh` makes the whole programs
  with the script player inside, on a Mac or Linux computer. They land in `dist`.

### Before you send it

```sh
gofmt -l .                         # lists files that need gofmt -w, so it should print nothing
go vet ./...
go test -short -race ./...         # quick run that skips real-browser tests
go test -race -timeout 20m ./...   # full run, takes up to ten minutes
```

`-race` needs a C compiler, such as gcc. Without one, leave it out: GitHub runs it for you.

While you work, `go test -short -race ./...` skips tests that launch a real browser, and
`go test -run NameOfTheTest ./app` runs only the tests that you need. The tests use small
stand-ins for Apple's and Google's tools, so they need no phones. Those with real browser phones run
only where a browser is installed. GitHub runs the same checks on every pull request.

If your change touches real phones, say on which computer and phone you tried it. If you couldn't try it,
say that too: that is fine, as long as it is known. `e2e/check.sh iphone`, `emulator` or
`containers` tries the whole cycle on real simulated phones, with a small app and backend made for it.

### Where things are

| Place | What is there |
| --- | --- |
| `app` | The program. `main.go` has the commands, `server.go` answers the page, `fleet.go` starts and stops phones. |
| `app/ios.go`, `android.go`, `emulator.go`, `webphone.go` | One kind of phone each |
| `app/crew.go`, `follower.go` | One phone moves the others |
| `app/checks.go`, `play.go`, `player.go`, `runs.go` | Checks, scripts and their results |
| `app/computers.go`, `helpers.go`, `lend.go`, `door.go` | Several computers |
| `app/web` | The page |
| `app/testdata/fakebin` | The Go stand-ins for Apple's, Google's and Docker's tools |
| `e2e`, `demo` | The tests on real phones, and the example team and the films |
| `docs`, `website` | The guides with an example of the setup file, and [phonecrew.vercel.app](https://phonecrew.vercel.app) with a [guide of its own](website/README.md) |
| `release` | Makes the downloads |

### What fits here

- **Truth first.** The README, the guides and the website claim only what [What is proven](docs/proven.md) says. If
  your change makes something work, or proves it, change that list too.
- **Light.** Phonecrew runs many phones on one computer, so it should do nothing while nobody looks. New
  dependencies need a good reason and a license that lets others sell the result.
- **Plain words.** Texts on the page and in the guides are short and clear for people who are not
  developers and whose first language is not English.
- **Safe.** Logins never go into logs, errors, or tool text responses (screenshots show whatever an app renders on
  screen), and nothing deletes a person's phones or data without asking.
- **Fair.** Phonecrew doesn't get around bot checks, sign-in protection or the terms of Apple and Google.

## How we treat each other

Be kind and stay with the matter. Insults, harassment and other people's private data are removed, and who goes
on with it is blocked. You can also
[report such things to GitHub](https://docs.github.com/en/communities/maintaining-your-safety-on-github/reporting-abuse-or-spam).

## License

Phonecrew is under the [Apache License 2.0](LICENSE). What you send is under the same license, as its section 5
says, and you keep your copyright. Send only what you may pass on, and name code that comes from others.
