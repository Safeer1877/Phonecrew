# usage: spike.sh <ram MB> <api>
RAM=$1 API=$2 A=$ANDROID_AVD_HOME
free_mb() { awk '/MemAvailable/{print int($2/1024)}' /proc/meminfo; }
disk() { df -m --output=used / /mnt | tail -n +2 | tr '\n' ' '; }
pid() { pgrep -f "qemu.*-port $1( |$)" | head -1; }
mem() { sudo awk '/^(Rss|Pss|Private_Dirty|Private_Clean|Shared_Clean):/{printf "%s%d ",$1,$2/1024}' /proc/$(pid $1)/smaps_rollup; }
sh_() { local p=$1; shift; adb -s emulator-$p shell "$@"; }
prop() { for i in $(seq 200); do [ "$(sh_ $1 getprop $2 2>/dev/null | tr -d '\r')" = "$3" ] && break; sleep 0.5; done; }
root() { adb -s emulator-$1 root >/dev/null; sleep 2; adb -s emulator-$1 wait-for-device; }
start() { local port=$1; shift; nohup emulator -avd light -port $port -no-window -no-audio -no-boot-anim -no-metrics -gpu swiftshader_indirect -lowram -feature QuickbootFileBacked "$@" > /tmp/$port.log 2>&1 & }
down() { adb -s emulator-$1 emu kill >/dev/null; for i in $(seq 90); do [ -z "$(pid $1)" ] && break; sleep 1; done; }
ids() { echo "ids $1: ssaid $(sh_ $1 'abx2xml /data/system/users/0/settings_ssaid.xml - 2>/dev/null || cat /data/system/users/0/settings_ssaid.xml' | grep -o 'userkey" value="[0-9A-F]\{12\}') gms $(sh_ $1 'grep -rhoE "android_?[iI]d\"[^/]{0,60}" /data/data/com.google.android.gms/shared_prefs/Checkin.xml /data/data/com.google.android.gsf/shared_prefs 2>/dev/null' | head -3 | tr '\n' ' ')"; }
mkdir -p $A/light.avd; echo "path=$A/light.avd" > $A/light.ini
grep -vE '^(AvdId|avd.ini.displayname|hw.ramSize|vm.heapSize|disk.dataPartition.size|hw.lcd|skin|hw.camera|hw.audio|showDeviceFrame|hw.cpu.ncore|sdcard|hw.sdCard|fastboot)' $A/src.avd/config.ini > $A/light.avd/config.ini
printf '%s\n' AvdId=light hw.ramSize=$RAM vm.heapSize=256 disk.dataPartition.size=2G hw.lcd.width=720 hw.lcd.height=1280 hw.lcd.density=320 hw.lcd.vsync=30 hw.camera.back=none hw.camera.front=none hw.audioInput=no hw.audioOutput=no hw.cpu.ncore=2 hw.sdCard=no fastboot.forceColdBoot=no >> $A/light.avd/config.ini
echo "### master $RAM $MODE"; start 5554; prop 5554 sys.boot_completed 1; root 5554
for p in com.google.android.youtube com.google.android.apps.youtube.music com.google.android.apps.photos com.google.android.apps.docs com.google.android.apps.maps com.google.android.apps.messaging com.google.android.calendar com.google.android.googlequicksearchbox com.google.android.apps.wellbeing com.google.android.apps.tachyon com.google.android.gm com.google.android.projection.gearhead com.google.android.videos com.google.android.dialer com.google.android.contacts com.google.android.deskclock com.google.android.tts com.google.android.markup com.google.android.feedback com.google.android.as com.google.android.settings.intelligence com.android.camera2 com.android.bips com.android.printspooler com.android.dreams.basic com.android.egg com.android.stk com.android.cellbroadcastreceiver com.google.android.cellbroadcastreceiver com.google.android.apps.restore com.google.android.apps.customization.pixel com.google.android.apps.wallpaper com.android.emulator.multidisplay com.android.traceur com.google.android.adservices.api com.google.android.ondevicepersonalization.services com.google.android.healthconnect.controller com.google.android.rkpdapp com.android.dynsystem com.google.android.partnersetup com.google.android.onetimeinitializer com.google.android.apps.pixelmigrate; do sh_ 5554 pm disable-user --user 0 $p >/dev/null 2>&1; done
for k in window_animation_scale transition_animation_scale animator_duration_scale; do sh_ 5554 settings put global $k 0; done
sh_ 5554 'svc bluetooth disable; settings put global bluetooth_on 0; pm list packages -e' | tr -d '\r' | sed 's/package://' | tr '\n' ' ' | fold -w 900; echo
sleep 20; ids 5554
sh_ 5554 'pm clear com.google.android.gsf; pm clear com.google.android.gms' | tr '\n' ' '
sh_ 5554 'am kill-all; sync'
cat /sys/block/*/queue/rotational | tr '\n' ' '; findmnt -T $A
sleep 3; t=$(date +%s); down 5554; echo "saved in $(( $(date +%s)-t ))s"; grep -iE 'snap|ram|feature' /tmp/5554.log | head -5; ls -lsh $A/light.avd/snapshots/default_boot; du -sm $A/light.avd
echo "### copies"; f0=$(free_mb); prev=$f0
for port in 5554 5556; do
  t=$(date +%s%N); start $port -read-only; prop $port sys.boot_completed 1; echo "copy $port ready $(( ($(date +%s%N)-t)/1000000 )) ms"
  sleep 15; now=$(free_mb); echo "copy $port system used +$((prev-now)) MB  $(mem $port)"; prev=$now
done
idle() { top -b -n 2 -d 10 | grep -E 'qemu|Cpu' | tail -3; }
for i in 1 2 3; do sleep 35; echo "after $i:"; idle; for port in 5554 5556; do echo "$port $(mem $port)"; done; done
sh_ 5556 top -b -n 1 -m 8 -d 5 | tail -9
sh_ 5556 dumpsys meminfo | tail -12 | head -9
echo "### paused"; adb -s emulator-5556 emu avd pause; adb -s emulator-5556 emu avd status; idle; adb -s emulator-5556 emu avd resume; sleep 2
t=$(date +%s%N); sh_ 5556 echo awake; echo "answers after $(( ($(date +%s%N)-t)/1000000 )) ms"
echo "### own id"; root 5556; t=$(date +%s%N); sh_ 5556 'stop; sleep 2; rm -f /data/system/users/0/settings_ssaid.xml*; setprop sys.boot_completed 0; start'; prop 5556 sys.boot_completed 1; echo "in $(( ($(date +%s%N)-t)/1000000 )) ms"; sleep 20; ids 5554; ids 5556; echo "5556 $(mem 5556)"
grep -iE 'snapshot|ram|mapp' /tmp/5556.log | head
sh_ 5556 'am start -W -a android.settings.SETTINGS' | grep -E 'Total|Wait'
