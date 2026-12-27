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
agent_device_version=v0.15.2 # only for its license; maestro-runner has code of the 0.15 series
ds_store_version=1.3.4 # places the icons in the window
macos=15.0             # idb needs it

version="$(sed -nE 's/^(const|var)? *version *= "(.*)"$/\2/p' app/main.go)"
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
go build -ldflags="-s -w" -o "$inside/MacOS/phonecrew" ./app
modules="$(go env GOMODCACHE)"
GOBIN= GOPATH="$work/go" GOMODCACHE="$modules" go install "github.com/mobai-app/simslim/cmd/simslim@v$simslim_version"
install -m 755 "$work/go/bin/darwin_arm64/simslim" "$tools/simslim"

# The licenses of everything that travels along, one file for each project.
licenses="$inside/Resources/licenses"

# keep <name> <folder> [find options]: every license and notice in the folder,
# also those of code from others that the project includes.
keep() {
	local name="$1" dir="$2" file found=
	shift 2
	while IFS= read -r file; do
		found=yes
		printf '===== %s =====\n\n' "${file#"$dir"/}"
		cat "$file"
		echo
	done < <(find "$dir" "$@" -type f \( -iname 'license*' -o -iname 'copying*' -o -iname 'notice*' -o -iname 'patents*' \) \
		! -name '*.go' ! -name '*.h' ! -name '*.sh' | sort) > "$licenses/$name.txt"
	[ -n "$found" ] || { echo "$name has no license file"; exit 1; }
}

# source_of <name> <repository> <commit or tag>: the source code of a project.
source_of() {
	git init -q "$work/source/$1"
	git -C "$work/source/$1" fetch -q --depth 1 "https://github.com/$2" "$3"
	git -C "$work/source/$1" checkout -q FETCH_HEAD
}

keep Phonecrew "$PWD" -maxdepth 1
cp THIRD_PARTY_NOTICES.md "$licenses/"
keep Go "$(go env GOROOT)" -maxdepth 1
# maestro-runner's own list of licenses is empty, so its modules are read from
# the program, like those of the others.
go version -m "$inside/MacOS/phonecrew" "$tools/simslim" "$tools/maestro-runner/bin/maestro-runner" |
	awk '$1 == "dep" || ($1 == "mod" && $3 != "(devel)" && $2 !~ /phone-simulators$/) { print $2 "@" $3 }' | sort -u |
	xargs go mod download -json | python3 -c '
import json, sys
text, at, read = sys.stdin.read(), 0, json.JSONDecoder()
while text[at:].strip():
    module, at = read.raw_decode(text, at + len(text[at:]) - len(text[at:].lstrip()))
    print(module["Path"] + "@" + module["Version"], module["Dir"])' |
	while read -r name dir; do keep "$(echo "$name" | tr / -)" "$dir"; done
keep maestro-runner "$tools/maestro-runner"
source_of idb facebook/idb "v$idb_version"
keep idb "$work/source/idb"
# The Swift packages inside idb.
python3 -c '
import json, sys
for package in json.load(open(sys.argv[1]))["pins"]:
    print(package["location"].removeprefix("https://github.com/").removesuffix(".git"), package["state"]["revision"])
' "$work/source/idb/Package.resolved" | while read -r repository commit; do
	name="$(basename "$repository")"
	source_of "$name" "$repository" "$commit"
	keep "$name" "$work/source/$name"
done
# Two projects whose code is inside others without its license file.
text() { curl -fsSL --retry 3 -o "$licenses/$1.txt" "https://raw.githubusercontent.com/$2/LICENSE"; }
text agent-device "callstackincubator/agent-device/$agent_device_version" # in maestro-runner
boringssl="$(grep -oE '[0-9a-f]{40}' "$work/source/swift-crypto/Sources/CCryptoBoringSSL/hash.txt")"
text boringssl "google/boringssl/$boringssl" # in swift-crypto and swift-nio-ssl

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
