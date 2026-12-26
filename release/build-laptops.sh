#!/bin/bash
# Makes Phonecrew for laptops that control the phones of another computer:
# dist/Phonecrew-<version>-windows.zip and dist/Phonecrew-<version>-linux.tar.gz.
# A Mac laptop uses the same app as the Mac with the phones, see build.sh.
#
# Needs go, python3 and zip, on any computer.
set -euo pipefail
cd "$(dirname "$0")/.."

winres_version=0.3.3 # puts the icon and the version into a Windows program

version="$(sed -nE 's/^(const|var)? *version *= "(.*)"$/\2/p' main.go)"
work="$(mktemp -d)"
trap 'rm -rf "$work" rsrc_windows_amd64.syso' EXIT
mkdir -p dist "$work/Phonecrew"

go run "github.com/tc-hib/go-winres@v$winres_version" simply --arch amd64 --manifest gui --icon docs/images/logo.png \
	--product-name Phonecrew --file-description Phonecrew --original-filename Phonecrew.exe \
	--copyright "afridi (https://github.com/Safeer1877)" --product-version "$version.0" --file-version "$version.0"
export CGO_ENABLED=0 GOARCH=amd64 GOFLAGS=-trimpath
# Without windowsgui, a black window would stay open beside the browser.
GOOS=windows go build -ldflags="-s -w -H windowsgui" -o "$work/Phonecrew/Phonecrew.exe" .
GOOS=linux go build -ldflags="-s -w" -o "$work/phonecrew" .

# The licenses of everything inside, in one file. A program with a module that
# has none is not made.
{
	for file in LICENSE NOTICE; do
		if [ -f "$file" ]; then printf '===== Phonecrew: %s =====\n\n' "$file"; cat "$file"; echo; fi
	done
	printf '===== Go =====\n\n'
	cat "$(go env GOROOT)/LICENSE"
	go version -m "$work/Phonecrew/Phonecrew.exe" "$work/phonecrew" | awk '$1 == "dep" { print $2 "@" $3 }' | sort -u |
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

sed 's/$/\r/' "$work/Licenses.txt" > "$work/Phonecrew/Licenses.txt"
sed 's/$/\r/' "release/If Windows blocks it.txt" > "$work/Phonecrew/If Windows blocks it.txt"
rm -f "dist/Phonecrew-$version-windows.zip"
(cd "$work" && zip -qr9 "$OLDPWD/dist/Phonecrew-$version-windows.zip" Phonecrew)
tar -C "$work" --owner=0 --group=0 --numeric-owner -czf "dist/Phonecrew-$version-linux.tar.gz" phonecrew Licenses.txt

ls -lh "dist/Phonecrew-$version-windows.zip" "dist/Phonecrew-$version-linux.tar.gz"
