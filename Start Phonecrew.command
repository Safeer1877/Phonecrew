#!/bin/bash
# Double-click this file to start Phonecrew. The first time, it downloads its
# tools into the folder .phonecrew/tools next to it (about 250 MB, no password
# needed). It uses the Xcode that is already on this Mac, and Android Studio if it is there.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
self="$here/$(basename "$0")"
cd "$here"
tools="$PWD/.phonecrew/tools"

# Exact versions. Each download is checked against its fingerprint (SHA-256).
go_version=1.27.5
go_sum=fc3e42ad253316ca380b8c79650e5949a2070035240bcba14020400eef19d2b0
runner_version=1.1.31
runner_sum=72e23157b6bd0eae9a9c90f4eb1e46b6d391c605fb5a386c3a83048ccf532039
idb_version=1.7.8
idb_sum=44369a2df0b62e3a1764de61bd09280999c7e9b27ea8f20bff1ea3a9db0302a2
simslim_version=0.19.0

stop() { printf '\n%s\n' "$1"; exit 1; }
trap 'echo; echo "The setup did not finish. Open this file again to retry."' ERR

[ "$(uname -s)/$(uname -m)" = Darwin/arm64 ] || stop "Phonecrew needs a Mac with Apple silicon (M1 or newer)."

work=
clean() { [ -z "$work" ] || { chmod -R u+w "$work"; rm -rf "$work"; }; }
trap clean EXIT

# get <address> <fingerprint> <folder>: download, check and unpack into a new folder.
get() {
	curl -fL --retry 3 --progress-bar -o "$work/file.tgz" "$1"
	[ "$(shasum -a 256 "$work/file.tgz" | cut -d' ' -f1)" = "$2" ] || stop "The download from $1 was damaged. Open this file again."
	rm -rf "$3"
	mkdir -p "$3"
	tar -xzf "$work/file.tgz" -C "$3"
	rm "$work/file.tgz"
}

# Everything that decides what gets installed. When it changes, for example
# after an update of this folder, the setup runs again.
stamp="$(cat "$self" go.sum app/*.go app/web/* | shasum -a 256 | cut -d' ' -f1)"
if [ "$(cat "$tools/stamp" 2>/dev/null)" != "$stamp" ]; then
	echo "Setting up Phonecrew. This takes a few minutes, and only happens the first time and after updates."
	mkdir -p "$tools"
	work="$(mktemp -d)"

	if [ "$(cat "$tools/maestro-runner/version" 2>/dev/null)" != "$runner_version" ]; then
		echo "1. The script player (maestro-runner)"
		get "https://registry.npmjs.org/@devicelab/maestro-runner-darwin-arm64/-/maestro-runner-darwin-arm64-$runner_version.tgz" "$runner_sum" "$work/runner"
		rm -rf "$tools/maestro-runner"
		mv "$work/runner/package" "$tools/maestro-runner"
		chmod +x "$tools/maestro-runner/bin/maestro-runner"
		echo "$runner_version" > "$tools/maestro-runner/version"
	fi

	if [ "$(cat "$tools/idb/version" 2>/dev/null)" != "$idb_version" ]; then
		echo "2. Live iPhone screens (idb, by Meta)"
		get "https://github.com/facebook/idb/releases/download/v$idb_version/idb-companion.macos-arm64.tar.gz" "$idb_sum" "$work/idb"
		rm -rf "$tools/idb"
		mv "$work/idb" "$tools/idb"
		echo "$idb_version" > "$tools/idb/version"
	fi

	echo "3. Building Phonecrew and SimSlim"
	go=go
	if ! go version 2>/dev/null | grep -qE "go1\.(2[7-9]|[3-9][0-9])"; then
		echo "   Go, the language they are written in, is removed again afterwards."
		get "https://go.dev/dl/go$go_version.darwin-arm64.tar.gz" "$go_sum" "$work/go"
		go="$work/go/go/bin/go"
	fi
	export GOTOOLCHAIN=local GOFLAGS=-trimpath
	if [ "$go" != go ]; then export GOPATH="$work/gopath" GOCACHE="$work/gocache"; fi
	"$go" build -ldflags="-s -w" -o "$tools/phonecrew.new" ./app
	mv "$tools/phonecrew.new" "$tools/phonecrew"
	if [ "$(cat "$tools/simslim.version" 2>/dev/null)" != "$simslim_version" ]; then
		GOBIN="$tools" "$go" install "github.com/mobai-app/simslim/cmd/simslim@v$simslim_version"
		echo "$simslim_version" > "$tools/simslim.version"
	fi
	echo "$stamp" > "$tools/stamp"
	clean
	work=
	echo "Ready."
fi

xcrun simctl help >/dev/null 2>&1 || echo "Note: for iPhones, install Xcode from the App Store and open it once."
[ -d "${ANDROID_HOME:-$HOME/Library/Android/sdk}/emulator" ] || echo "Note: for Android phones, Phonecrew can fetch Google's tools. Its page shows how."

trap - ERR EXIT
exec "$tools/phonecrew" "$@"
