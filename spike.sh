A=$ANDROID_AVD_HOME
free_mb() { awk '/MemAvailable/{print int($2/1024)}' /proc/meminfo; }
pss() { local p=$(pgrep -f "qemu.*-port $1( |$)" | head -1); awk '/^Pss:/{print int($2/1024)}' /proc/$p/smaps_rollup; }
up() { # port args...
  local port=$1; shift; local t=$(date +%s)
  nohup emulator "$@" -port $port -no-window -no-audio -no-boot-anim -no-metrics -no-snapshot-save -gpu swiftshader_indirect > /tmp/$port.log 2>&1 &
  for i in $(seq 240); do [ "$(adb -s emulator-$port shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = 1 ] && break; sleep 1; done
  echo "port $port booted in $(( $(date +%s)-t ))s"; }
down() { adb -s emulator-$1 emu kill >/dev/null; for i in $(seq 30); do pgrep -f "qemu.*-port $1" >/dev/null || break; sleep 1; done; }
ids() { adb -s emulator-$1 root >/dev/null; sleep 3; adb -s emulator-$1 wait-for-device
  echo "ids $1: ssaid-key $(adb -s emulator-$1 shell 'abx2xml /data/system/users/0/settings_ssaid.xml - 2>/dev/null || cat /data/system/users/0/settings_ssaid.xml' | grep -o 'userkey" value="[0-9A-F]\{12\}' ) gsf $(adb -s emulator-$1 shell "content query --uri content://com.google.android.gsf.gservices --where \"name='android_id'\"" 2>&1 | head -1 | cut -c1-90)"; }
echo "### stock"; f0=$(free_mb); up 5554 -avd src; sleep 45; echo "stock pss $(pss 5554) MB, system used $((f0-$(free_mb))) MB"; ids 5554; down 5554
echo "### make light master"
mkdir -p $A/light.avd; sed "s#^path=.*#path=$A/light.avd#;/^path.rel/d" $A/src.ini > $A/light.ini
grep -vE '^(AvdId|avd.ini.displayname|hw.ramSize|vm.heapSize|disk.dataPartition.size|hw.lcd|skin|hw.camera|hw.audio|hw.sensors|hw.gps|showDeviceFrame|hw.cpu.ncore|sdcard|fastboot)' $A/src.avd/config.ini > $A/light.avd/config.ini
cat >> $A/light.avd/config.ini <<C
AvdId=light
avd.ini.displayname=light
hw.ramSize=1536
vm.heapSize=256
disk.dataPartition.size=2G
hw.lcd.width=720
hw.lcd.height=1280
hw.lcd.density=320
hw.camera.back=none
hw.camera.front=none
hw.audioInput=no
hw.audioOutput=no
hw.cpu.ncore=2
C
O="-avd light -lowram -memory 1536 -cores 2"
up 5554 $O; adb -s emulator-5554 root; sleep 3; adb -s emulator-5554 wait-for-device
adb -s emulator-5554 shell pm list packages -e | sort | tr -d '\r' | tr '\n' ' '; echo
for p in com.google.android.youtube com.google.android.apps.youtube.music com.google.android.apps.photos com.google.android.apps.docs com.google.android.apps.maps com.google.android.apps.messaging com.google.android.calendar com.google.android.googlequicksearchbox com.google.android.apps.wellbeing com.google.android.apps.tachyon com.google.android.gm com.google.android.projection.gearhead com.google.android.videos com.google.android.dialer com.google.android.contacts com.google.android.deskclock com.google.android.tts com.google.android.markup com.google.android.apps.nexuslauncher.nope com.google.android.feedback com.google.android.as com.google.android.settings.intelligence com.android.camera2 com.android.bips com.android.printspooler com.android.dreams.basic com.android.egg com.android.stk com.android.cellbroadcastreceiver com.google.android.cellbroadcastreceiver com.google.android.apps.restore com.google.android.apps.customization.pixel com.google.android.apps.wallpaper com.android.emulator.multidisplay com.android.traceur; do adb -s emulator-5554 shell pm disable-user --user 0 $p >/dev/null 2>&1; done
for k in window_animation_scale transition_animation_scale animator_duration_scale; do adb -s emulator-5554 shell settings put global $k 0; done
sleep 20; echo "light first boot pss $(pss 5554)"
adb -s emulator-5554 shell 'pm clear com.google.android.gsf; pm clear com.google.android.gms' 
adb -s emulator-5554 shell 'am kill-all'; sleep 10
echo "snapshot: $(adb -s emulator-5554 emu avd snapshot save crew | tr '\r\n' ' ')"; ids 5554
adb -s emulator-5554 shell 'pm clear com.google.android.gsf; pm clear com.google.android.gms; rm -f /data/system/users/0/settings_ssaid.xml*; sync'
adb -s emulator-5554 shell reboot -p; sleep 8; down 5554; du -sh $A/light.avd; tail -3 /tmp/5554.log
for mode in snapshot cold; do
  echo "### copies: $mode"; f0=$(free_mb); prev=$f0
  for port in 5554 5556 5558 5560; do
    if [ $mode = snapshot ]; then up $port $O -read-only -snapshot crew -no-snapshot-update-time; else up $port $O -read-only -no-snapshot-load; fi
    sleep 25; now=$(free_mb); echo "copy $port pss $(pss $port) MB, system used +$((prev-now)) MB, load $(cut -d' ' -f1 /proc/loadavg)"; prev=$now
  done
  for port in 5554 5556 5558 5560; do ids $port; done
  echo "gms running: $(adb -s emulator-5554 shell pidof com.google.android.gms.persistent)"
  grep -iE 'snapshot|error' /tmp/5556.log | head -5
  adb -s emulator-5556 shell dumpsys meminfo 2>/dev/null | grep -A14 'Total PSS by process' ; adb -s emulator-5556 shell dumpsys meminfo | tail -12 | head -10
  du -sh $A; for port in 5554 5556 5558 5560; do down $port; done
done
