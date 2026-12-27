#!/bin/bash
# Gives the website the version that is in app/main.go: on the page, and in the
# download addresses. With --check it changes nothing, and fails if they differ.
set -euo pipefail
cd "$(dirname "$0")"

version="$(sed -nE 's/^(const|var)? *version *= "(.*)"$/\2/p' ../app/main.go)"
[ -n "$version" ] || { echo "app/main.go has no version" >&2; exit 1; }
page="$(sed -E "s/Phonecrew-[0-9]+\.[0-9]+\.[0-9]+/Phonecrew-$version/g; s/(class=\"version\">|\"softwareVersion\": \")[0-9.]+/\1$version/" index.html)"

if [ "${1:-}" = --check ]; then
	[ "$page" = "$(cat index.html)" ] || { echo "The website is not at version $version. Run website/version.sh" >&2; exit 1; }
	echo "The website is at version $version."
else
	printf '%s\n' "$page" > index.html
	echo "The website is at version $version now. Look whether the sizes under the downloads are still right."
fi
