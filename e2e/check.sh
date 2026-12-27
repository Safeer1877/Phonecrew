#!/bin/sh
# Runs the whole cycle on real simulated phones: e2e/check.sh iphone|emulator|containers
# The scripts read each phone's own login and IP on its screen, so a pass means
# the app, the relay, the logins and the order of steps all worked.
set -eu
cd "$(dirname "$0")/.."
fleet=e2e/$1.yaml
export RELAY_KEY=e2e-only-key
mkdir -p e2e/build
go build -o e2e/build/phonecrew ./app
go build -o e2e/build/backend ./e2e/backend
go build -o e2e/build/byhand ./e2e/byhand
crew() { word=$1; shift; echo "== phonecrew $word $*"; e2e/build/phonecrew "$word" -f "$fleet" "$@"; }

e2e/build/backend 2>e2e/build/backend.log &
backend=$!
finish() {
	status=$?
	trap - EXIT
	[ $status = 0 ] || for f in e2e/build/backend.log $(find e2e/.phonecrew -name '*.log' -o -name log.txt 2>/dev/null); do
		echo "== $f"; tail -40 "$f"
	done
	if [ $status != 0 ] && [ "$1" = containers ]; then
		for name in $(docker ps -a --filter name=phonecrew. --format '{{.Names}}'); do
			echo "== docker logs $name"; docker logs --tail 40 "$name"
			docker exec "$name" sh -c 'ls -l /dev/binder* /dev/binderfs; mount | grep binder' || true
		done
	fi
	kill $backend
	crew down --erase || status=1
	exit $status
}
trap "finish $1" EXIT

crew check
crew speed
crew status
if [ "$1" = emulator ]; then
	# The phones continue from a saved moment, and slept during the speed test, so
	# their clocks must catch up.
	for phone in $(adb devices | awk '/^emulator/ {print $1}'); do
		late=$(($(date +%s) - $(adb -s "$phone" shell date +%s | tr -d '\r')))
		echo "$phone is $late seconds behind"
		[ "${late#-}" -le 5 ]
	done
fi
crew do shot e2e/build/shots
crew run shift
crew do stop
crew do launch --only guards-1
crew down --only guards-2
crew up            # guards-2 comes back, the others are left alone
crew run --only guards
echo "== By hand, through MCP"
e2e/build/byhand e2e/build/phonecrew "$fleet"
echo "== What the backend saw"
cat e2e/build/backend.log
