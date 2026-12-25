#!/bin/sh
# Builds e2e/build/Crew.app for the iPhone simulator, without an Xcode project.
set -eu
cd "$(dirname "$0")"
app=../build/Crew.app
rm -rf "$app"
mkdir -p "$app"
xcrun -sdk iphonesimulator swiftc -parse-as-library -O \
	-target "$(uname -m)-apple-ios17.0-simulator" CrewApp.swift -o "$app/Crew"
cp Info.plist "$app/Info.plist"
codesign --force --sign - "$app"
