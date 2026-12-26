#!/bin/bash
# Makes dist/Phonecrew-<version>.dmg, the Mac app, on a Linux computer. Mac
# minutes are expensive, and nothing here needs a Mac.
#
# Needs go, cmake, a C compiler, python3 with pip, zlib and hfsprogs.
set -euo pipefail
cd "$(dirname "$0")/.."

# Exact versions. The helpers inside the app are the ones the Start file uses.
eval "$(grep -E '^(runner|idb|simslim)_(version|sum)=[0-9a-f.]+$' "Start Phonecrew.command")"
rcodesign_version=0.29.0 # signs Mac apps
rcodesign_sum=dbe85cedd8ee4217b64e9a0e4c2aef92ab8bcaaa41f20bde99781ff02e600002
image_commit=c3ea1b21ecd874021081ff1205351bde2db22a06 # makes disk images; Mozilla uses it for Firefox
ds_store_version=1.3.4 # places the icons in the window
macos=15.0             # idb needs it

version="$(sed -nE 's/^(const|var)? *version *= "(.*)"$/\2/p' main.go)"
work="$(mktemp -d)"
trap 'chmod -R u+w "$work"; rm -rf "$work"' EXIT
mkdir -p dist "$work/get"

# get <address> <fingerprint> <folder>: download, check and unpack.
get() {
	curl -fsSL --retry 3 -o "$work/get/file" "$1"
	echo "$2  $work/get/file" | sha256sum --check --quiet
	mkdir -p "$3"
	tar -xzf "$work/get/file" -C "$3"
}

echo "Phonecrew $version: downloads"
tools="$work/tools"
get "https://registry.npmjs.org/@devicelab/maestro-runner-darwin-arm64/-/maestro-runner-darwin-arm64-$runner_version.tgz" "$runner_sum" "$work/runner"
get "https://github.com/facebook/idb/releases/download/v$idb_version/idb-companion.macos-arm64.tar.gz" "$idb_sum" "$tools/idb"
get "https://github.com/indygreg/apple-platform-rs/releases/download/apple-codesign%2F$rcodesign_version/apple-codesign-$rcodesign_version-x86_64-unknown-linux-musl.tar.gz" "$rcodesign_sum" "$work/sign"
git -C "$work" init -q image
git -C "$work/image" fetch -q --depth 1 https://github.com/mozilla/libdmg-hfsplus "$image_commit"
git -C "$work/image" checkout -q FETCH_HEAD
python3 -m pip install -q --disable-pip-version-check --target "$work/python" "ds_store==$ds_store_version"
mv "$work/runner/package" "$tools/maestro-runner"
chmod +x "$tools/maestro-runner/bin/maestro-runner"

echo "Building"
# Encrypted images are not needed, and that part doesn't build with a current OpenSSL.
sed -i 's/^INCLUDE(FindOpenSSL)//' "$work/image/dmg/CMakeLists.txt"
{
	cmake -S "$work/image" -B "$work/made" -DCMAKE_BUILD_TYPE=Release -DCMAKE_POLICY_VERSION_MINIMUM=3.5
	make -C "$work/made" -j4 dmg-bin hfsplus
} > "$work/make.log" 2>&1 || { cat "$work/make.log"; exit 1; }

bundle="$work/disk/Phonecrew.app"
inside="$bundle/Contents"
mkdir -p "$inside/MacOS" "$inside/Resources/licenses"
export CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 GOFLAGS=-trimpath
go build -ldflags="-s -w" -o "$inside/MacOS/phonecrew" .
modules="$(go env GOMODCACHE)"
GOBIN= GOPATH="$work/go" GOMODCACHE="$modules" go install "github.com/mobai-app/simslim/cmd/simslim@v$simslim_version"
install -m 755 "$work/go/bin/darwin_arm64/simslim" "$tools/simslim"

# The licenses of everything that travels along.
curl -fsSL --retry 3 -o "$inside/Resources/licenses/idb.txt" "https://raw.githubusercontent.com/facebook/idb/v$idb_version/LICENSE"
cp "$tools/maestro-runner/LICENSE" "$inside/Resources/licenses/maestro-runner.txt"
{
	echo "Go $(go env GOROOT)"
	go version -m "$inside/MacOS/phonecrew" "$tools/simslim" |
		awk '$1 == "dep" || ($1 == "mod" && $3 != "(devel)" && $2 !~ /phone-simulators$/) { print $2 "@" $3 }' | sort -u |
		xargs go mod download -json | python3 -c '
import json, sys
text, at, read = sys.stdin.read(), 0, json.JSONDecoder()
while text[at:].strip():
    module, at = read.raw_decode(text, at + len(text[at:]) - len(text[at:].lstrip()))
    print(module["Path"], module["Dir"])'
} | while read -r name dir; do
	found="$(find "$dir" -maxdepth 1 -iname 'license*' -o -maxdepth 1 -iname 'copying*' | head -1)"
	[ -n "$found" ] || { echo "$name has no license file"; exit 1; }
	install -m 644 "$found" "$inside/Resources/licenses/$(echo "$name" | tr / -).txt"
done

# The same tools always give the same file, so an update unpacks them again
# only when they changed.
tar -C "$tools" --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -cf - . | gzip -9n > "$inside/Resources/tools.tar.gz"
sha256sum "$inside/Resources/tools.tar.gz" | cut -c1-16 > "$inside/Resources/tools.id"

cp release/Phonecrew.icns "$inside/Resources/"
cat > "$inside/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key><string>Phonecrew</string>
	<key>CFBundleIdentifier</key><string>io.github.safeer1877.phonecrew</string>
	<key>CFBundleExecutable</key><string>phonecrew</string>
	<key>CFBundleIconFile</key><string>Phonecrew</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
	<key>CFBundleShortVersionString</key><string>$version</string>
	<key>CFBundleVersion</key><string>$version</string>
	<key>CFBundleSupportedPlatforms</key><array><string>MacOSX</string></array>
	<key>LSMinimumSystemVersion</key><string>$macos</string>
	<key>LSApplicationCategoryType</key><string>public.app-category.developer-tools</string>
	<key>NSHighResolutionCapable</key><true/>
	<key>NSLocalNetworkUsageDescription</key><string>Phonecrew uses it to control the phones of another computer that you joined.</string>
</dict>
</plist>
PLIST

# Sealed, but without a developer account: the Mac asks once whether to trust
# it. Without the seal it would call the app damaged.
sign="$(find "$work/sign" -name rcodesign -type f)"
"$sign" sign "$bundle" 2> "$work/sign.log" || { cat "$work/sign.log"; exit 1; }

echo "Making the disk image"
cp "release/If the Mac blocks it.txt" "$work/disk/"
PYTHONPATH="$work/python" python3 release/layout.py "$work/disk/.DS_Store"
image="$work/image.hfs"
truncate -s "$(($(du -sm "$work/disk" | cut -f1) + 20))M" "$image"
mkfs.hfsplus -v "Phonecrew" "$image" > /dev/null
hfsplus="$work/made/hfs/hfsplus"
"$hfsplus" "$image" addall "$work/disk" / > /dev/null
"$hfsplus" "$image" symlink /Applications /Applications > /dev/null
# The image tool gives new files no rights to start.
"$hfsplus" "$image" chmod 755 /Phonecrew.app/Contents/MacOS/phonecrew > /dev/null
fsck.hfsplus -fn "$image" > "$work/fsck.log" 2>&1 || { cat "$work/fsck.log"; exit 1; }
"$work/made/dmg/dmg" build "$image" "dist/Phonecrew-$version.dmg" > /dev/null

ls -lh "dist/Phonecrew-$version.dmg"
