#!/bin/bash
# Makes Phonecrew for Windows and Linux, each as one program with its helper
# tools inside: dist/Phonecrew-<version>-windows.zip,
# dist/Phonecrew-<version>-linux.tar.gz and dist/Phonecrew-<version>-linux-arm64.tar.gz.
# For the Mac app see build.sh.
#
# Needs go, python3, curl and zip, on any computer.
set -euo pipefail
cd "$(dirname "$0")/.."

winres_version=0.3.3 # puts the icon and the version into a Windows program
eval "$(grep -E '^runner_version=[0-9.]+$' "Start Phonecrew.command")"
eval "$(grep -oE '^agent_device_version=v[0-9.]+' release/build.sh)"

version="$(sed -nE 's/^(const|var)? *version *= "(.*)"$/\2/p' app/main.go)"
work="$(mktemp -d)"
trap 'chmod -R u+w "$work"; rm -rf "$work" app/rsrc_windows_amd64.syso app/dist' EXIT
mkdir -p dist app/dist "$work/Phonecrew"

# The script player. Its maker has no program for Windows, but it is made to be
# built there too. The helper apps that it puts on Android phones travel with it,
# unchanged, as their license asks.
runner="github.com/devicelab-dev/maestro-runner"
runner_dir="$(go mod download -json "$runner@v$runner_version" | python3 -c 'import json, sys; print(json.load(sys.stdin)["Dir"])')"
mkdir -p "$work/runner" && cp -R "$runner_dir/." "$work/runner" && chmod -R u+w "$work/runner"

sha256_file() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | awk '{print $1}'
	else
		shasum -a 256 "$1" | awk '{print $1}'
	fi
}

tar_tools() {
	local dir="$1" entry="$2" out="$3"
	if tar --version 2>/dev/null | grep -q 'GNU tar'; then
		tar -C "$dir" --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner --mode=u+rwX,go+rX -cf - "$entry" | gzip -9n > "$out"
	else
		chmod -R u+rwX,go+rX "$dir/$entry"
		TZ=UTC find "$dir/$entry" -exec touch -t 197001010000 {} +
		COPYFILE_DISABLE=1 tar -C "$dir" --uid 0 --gid 0 --numeric-owner -cf - "$entry" | gzip -9n > "$out"
	fi
}

tar_release() {
	local dir="$1" out="$2"
	shift 2
	if tar --version 2>/dev/null | grep -q 'GNU tar'; then
		tar -C "$dir" --owner=0 --group=0 --numeric-owner -czf "$out" "$@"
	else
		COPYFILE_DISABLE=1 tar -C "$dir" --uid 0 --gid 0 --numeric-owner -czf "$out" "$@"
	fi
}

# program <system> <processor> <file>: builds Phonecrew with its tools inside.
program() {
	local tools="$work/tools-$1-$2/maestro-runner" end=
	[ "$1" != windows ] || end=.exe
	mkdir -p "$tools/bin" "$tools/drivers"
	(cd "$work/runner" && GOOS=$1 GOARCH=$2 go build -ldflags="-s -w" -o "$tools/bin/maestro-runner$end" .)
	cp -R "$runner_dir/drivers/android" "$runner_dir/drivers/LICENSE-BINARIES.md" "$tools/drivers/"
	cp "$runner_dir/LICENSE" "$tools/"
	chmod -R u+w "$work/tools-$1-$2"
	# The same tools always give the same file, so an update unpacks them again
	# only when they changed.
	tar_tools "$work/tools-$1-$2" maestro-runner app/dist/tools.tar.gz
	sha256_file app/dist/tools.tar.gz | cut -c1-16 | tr -d '\n' > app/dist/tools.id
	local flags="-s -w"
	# Without windowsgui, a black window would stay open beside the browser.
	[ "$1" != windows ] || flags="$flags -H windowsgui"
	GOOS=$1 GOARCH=$2 go build -tags tools -ldflags="$flags" -o "$3" ./app
}

go run "github.com/tc-hib/go-winres@v$winres_version" simply --out app/rsrc --arch amd64 --manifest gui --icon docs/images/logo.png \
	--product-name Phonecrew --file-description Phonecrew --original-filename Phonecrew.exe \
	--copyright "afridi (https://github.com/Safeer1877)" --product-version "$version.0" --file-version "$version.0"
export CGO_ENABLED=0 GOFLAGS=-trimpath
mkdir -p "$work/amd64" "$work/arm64"
program windows amd64 "$work/Phonecrew/Phonecrew.exe"
program linux amd64 "$work/amd64/phonecrew"
program linux arm64 "$work/arm64/phonecrew"

# The licenses of everything inside, in one file. A program with a module that
# has none is not made.
{
	for file in LICENSE NOTICE THIRD_PARTY_NOTICES.md; do
		if [ -f "$file" ]; then printf '===== Phonecrew: %s =====\n\n' "$file"; cat "$file"; echo; fi
	done
	printf '===== agent-device, parts of which are in maestro-runner =====\n\n'
	curl -fsSL --retry 3 "https://raw.githubusercontent.com/callstackincubator/agent-device/$agent_device_version/LICENSE"
	printf '\n===== Go =====\n\n'
	cat "$(go env GOROOT)/LICENSE"
	{
		echo "$runner@v$runner_version"
		go version -m "$work/Phonecrew/Phonecrew.exe" "$work"/a*64/phonecrew "$work"/tools-*/maestro-runner/bin/* | awk '$1 == "dep" { print $2 "@" $3 }'
	} | sort -u |
		xargs go mod download -json | python3 -c '
import json, sys
text, at, read = sys.stdin.read(), 0, json.JSONDecoder()
while text[at:].strip():
    module, at = read.raw_decode(text, at + len(text[at:]) - len(text[at:].lstrip()))
    print(module["Path"] + "@" + module["Version"], module["Dir"])' |
		while read -r name dir; do
			found=
			while IFS= read -r file; do
				found=yes
				printf '\n===== %s: %s =====\n\n' "$name" "${file#"$dir"/}"
				cat "$file"
			done < <(find "$dir" -type f \( -iname 'license*' -o -iname 'copying*' -o -iname 'notice*' -o -iname 'patents*' \) ! -name '*.go' | sort)
			[ -n "$found" ] || { echo "$name has no license file" >&2; exit 1; }
		done
} > "$work/Licenses.txt"

awk '{printf "%s\r\n", $0}' "$work/Licenses.txt" > "$work/Phonecrew/Licenses.txt"
awk '{printf "%s\r\n", $0}' "release/If Windows blocks it.txt" > "$work/Phonecrew/If Windows blocks it.txt"
rm -f "dist/Phonecrew-$version-windows.zip"
(cd "$work" && zip -qr9 "$OLDPWD/dist/Phonecrew-$version-windows.zip" Phonecrew)
for arch in amd64 arm64; do
	name="Phonecrew-$version-linux"
	[ $arch = amd64 ] || name="$name-$arch"
	cp "$work/Licenses.txt" "$work/$arch/"
	tar_release "$work/$arch" "dist/$name.tar.gz" phonecrew Licenses.txt
done

ls -lh "dist/Phonecrew-$version-"*
