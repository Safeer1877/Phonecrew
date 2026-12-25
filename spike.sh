used() { sync; df -k /System/Volumes/Data | awk 'NR==2{print int($3/1024)}'; }
mem() { memory_pressure -Q | tail -1; }
simcpu() { ps -A -o %cpu=,rss=,ppid=,pid=,command= | awk '/CoreSimulator|launchd_sim/{c+=$1;r+=$2;n++}END{printf "sim processes %d cpu %.0f%% rss %d MB\n",n,c,r/1024}'; }
now() { perl -MTime::HiRes=time -e 'printf "%.0f",time*10'; }
lap() { echo "$1 $(( ($(now)-T) ))/10 s, disk +$(( $(used)-U )) MB"; T=$(now); U=$(used); }
sysctl -n machdep.cpu.brand_string hw.memsize hw.ncpu; xcodebuild -version
xcrun simctl shutdown all; T=$(now); U=$(used); mem
m=$(xcrun simctl create crew-master "iPhone 17"); lap "create master"
simslim on $m >/dev/null; lap "simslim master"
xcrun simctl bootstatus $m -b >/dev/null; lap "first boot of master"; sleep 20; simcpu; lap wait
xcrun simctl shutdown $m; lap shutdown
for i in 1 2 3; do
  c=$(xcrun simctl clone $m crew-$i); lap "clone $i"
  simslim on $c | tail -2; lap "simslim clone $i"
  xcrun simctl bootstatus $c -b >/dev/null; lap "boot clone $i"
  sleep 20; simcpu; mem; T=$(now); lap "settled $i"
done
f=$(xcrun simctl create crew-fresh "iPhone 17"); simslim on $f >/dev/null; T=$(now); U=$(used); xcrun simctl bootstatus $f -b >/dev/null; lap "boot of a fresh one, for comparison"
sleep 60; simcpu; top -l 2 -n 8 -o cpu -stats command,cpu,mem | tail -9
T=$(now); brew tap facebook/fb >/dev/null 2>&1; brew install idb-companion 2>&1 | tail -3; lap "idb companion"; idb_companion --version
