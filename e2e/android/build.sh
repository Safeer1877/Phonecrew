#!/bin/sh
# Builds e2e/build/crew.apk with the Android SDK's own tools, without Gradle.
set -eu
cd "$(dirname "$0")"
tools=$(ls -d "$ANDROID_HOME"/build-tools/* | sort -V | tail -1)
platform=$(ls -d "$ANDROID_HOME"/platforms/android-* | sort -V | tail -1)/android.jar
out=../build/android
rm -rf "$out" ../build/crew.apk
mkdir -p "$out/classes"
"$tools/aapt2" link -I "$platform" --manifest AndroidManifest.xml -o "$out/unsigned.apk"
javac --release 11 -classpath "$platform" -d "$out/classes" src/com/example/crew/*.java
"$tools/d8" --min-api 26 --lib "$platform" --output "$out" "$out"/classes/com/example/crew/*.class
(cd "$out" && zip -q unsigned.apk classes.dex)
"$tools/zipalign" -f 4 "$out/unsigned.apk" "$out/aligned.apk"
# A throwaway key: this app never leaves the test machine.
keytool -genkeypair -keystore "$out/key.jks" -storepass phonecrew -alias test \
	-keyalg RSA -keysize 2048 -dname CN=test 2>/dev/null
"$tools/apksigner" sign --ks "$out/key.jks" --ks-pass pass:phonecrew --out ../build/crew.apk "$out/aligned.apk"
