# Third-party software

Phonecrew itself is under the [Apache License 2.0](LICENSE). It builds on the projects
below, which keep their own licenses. The full texts travel with every download: in
`Phonecrew.app/Contents/Resources/licenses` for the Mac, and in `Licenses.txt` for
Windows and Linux.

## Not open source

maestro-runner, which plays the scripts, comes with helper apps by
[DeviceLab](https://devicelab.dev) that run on the phones. They are **free to use, also
commercially, but not open source**:

- `drivers/android/devicelab-android-driver.apk` and `devicelab-android-driver-test.apk`
- `drivers/ios/devicelab-ios-agent/simulator` and `drivers/ios/devicelab-ios-agent/device`, in the
  Mac app only

If you share or sell Phonecrew, or your own version of it, with these files inside:

- pass them on unchanged, together with maestro-runner and its file
  `drivers/LICENSE-BINARIES.md`;
- don't use them without maestro-runner, and don't take them apart.

[DeviceLab's license](https://github.com/devicelab-dev/maestro-runner/blob/v1.1.31/drivers/LICENSE-BINARIES.md)
has the exact terms. The iPhone helper also contains test frameworks from Apple's
Xcode, which stay under Apple's terms.

## In the downloads

The programs for Windows and Linux contain only the projects that are marked with •.

| Project | Used for | License |
| --- | --- | --- |
| • [maestro-runner](https://github.com/devicelab-dev/maestro-runner) | Playing scripts | Apache 2.0, except the helper apps above |
| [WebDriverAgent](https://github.com/appium/WebDriverAgent), in maestro-runner | Scripts on iPhones | BSD 3-Clause |
| • [agent-device](https://github.com/callstackincubator/agent-device), in maestro-runner | Scripts on iPhones | MIT |
| • [Appium's UiAutomator2 server](https://github.com/appium/appium-uiautomator2-server) and [settings app](https://github.com/appium/io.appium.settings), in maestro-runner | Scripts on Android | Apache 2.0 |
| [idb](https://github.com/facebook/idb) by Meta | Live iPhone screens | MIT |
| Swift packages by Apple, gRPC and the Swift Server group, in idb | Connections | Apache 2.0 |
| [BoringSSL](https://github.com/google/boringssl), in idb | Encryption | Apache 2.0 |
| [Zstandard](https://github.com/facebook/zstd), in idb | Compression | BSD 3-Clause |
| [SimSlim](https://github.com/MobAI-App/simslim) | Making iPhones lighter | MIT |
| • [zoes-device](https://github.com/mingo023/zoes-device) | Live screens and input | MIT |
| • [scrcpy server](https://github.com/Genymobile/scrcpy), in zoes-device | Live Android screens | Apache 2.0 |
| • Android screen reader (`android/reader/reader.jar`), in zoes-device | Live Android UI reading (compiled from `Reader.java`, uiautomator dump format) | MIT (with Apache 2.0 notice for AOSP format) |
| • [sim-ax-settings](https://github.com/EvanBacon/serve-sim), in zoes-device | iPhone settings | Apache 2.0 |
| • [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk) | Connecting AI apps | Apache 2.0 and MIT |
| • [gRPC for Go](https://github.com/grpc/grpc-go) | Talking to idb | Apache 2.0 |
| • [Go](https://go.dev) and its `golang.org/x` packages | The language | BSD 3-Clause |
| • [yaml.v3](https://github.com/go-yaml/yaml) | Setup files | MIT and Apache 2.0 |
| • [coder/websocket](https://github.com/coder/websocket) | Live connections | ISC |
| • Smaller Go packages inside Phonecrew, SimSlim and maestro-runner | | MIT, BSD, ISC or Apache 2.0 |

None of these is under a license such as the GPL, which would ask you to publish your
own changes.

## In the demo film

The short clips inside the made-up photo app in `docs/images/demo.webp` and
`website/films/demo.mp4` are from [Coverr](https://coverr.co/license). The film may be shown and
shared, but the clips may not be taken out of it and passed on by themselves.

## Not in the downloads

These are installed by you or downloaded on your request, under their makers' terms:
Xcode and its simulators (Apple), Android Studio, its emulator and system images
(Google), Google Chrome, Microsoft Edge or Brave, Docker, and
[redroid](https://github.com/remote-android/redroid-doc).
`Start Phonecrew.command` downloads maestro-runner, idb and SimSlim from their makers.

The programs that `release/build.sh` uses to make the disk image and to sign the app
are not part of the app.
