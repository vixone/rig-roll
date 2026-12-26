#!/bin/sh
# Runs rig-roll's tests in a Linux container, as a normal user, with Node and
# no git name.
#
#   scripts/linux-test.sh                    go test ./...
#   scripts/linux-test.sh -count=20 -run X ./internal/factory
#   scripts/linux-test.sh --ci [runs] [go test args]
#
# --ci runs the tests as GitHub does, but harder: 10 runs, or as many as said,
# each in a new container with empty caches, 2 processors, and other load
# beside the tests. It ends with each test that failed and in how many runs.
#
# Needs Docker. Run it from the top folder of the repository.
set -eu

runs=
if [ "${1:-}" = --ci ]; then
	shift
	runs=10
	case ${1:-} in
	'' | *[!0-9]*) ;;
	*)
		runs=$1
		shift
		;;
	esac
fi

if ! command -v docker >/dev/null 2>&1; then
	echo "linux-test: Docker is not installed, so the Linux tests cannot run." >&2
	exit 1
fi
if ! docker info >/dev/null 2>&1; then
	echo "linux-test: Docker is installed but not running. Start it and try again." >&2
	exit 1
fi
cd "$(dirname "$0")/.."

# Go from go.mod, Node 22 (22.19 or newer loads the .ts extension directly).
go_version=$(awk '/^go /{print $2; exit}' go.mod)
image=rigroll-linux-test:go$go_version
docker build -q -t "$image" - >/dev/null <<EOF_IMAGE
FROM golang:$go_version
COPY --from=node:22-bookworm-slim /usr/local/bin/node /usr/local/bin/node
RUN apt-get update -qq && apt-get install -qq -y git openssh-server >/dev/null && rm -rf /var/lib/apt/lists/* \
 && useradd -m tester
USER tester
ENV GOFLAGS=-mod=mod GOTOOLCHAIN=local
WORKDIR /home/tester
EOF_IMAGE

if [ $# -eq 0 ]; then
	set -- ./...
fi

# The source without .git and rig-roll's own working folders.
source_tar() {
	COPYFILE_DISABLE=1 tar --no-xattrs --exclude=./.git --exclude=./.rig-roll --exclude=./.testhub --exclude=./dist -cf "$1" .
}

if [ -z "$runs" ]; then
	# Mounted read-only and copied to a folder the normal user owns.
	docker run --rm -v "$PWD":/src:ro "$image" sh -c '
		set -eu
		mkdir rig-roll
		tar -C /src --exclude=./.git --exclude=./.rig-roll --exclude=./.testhub --exclude=./dist -cf - . | tar -C rig-roll -xf -
		cd rig-roll
		node --version
		go test "$@"
	' linux-test "$@"
	exit
fi

name=rigroll-linux-test-ci
dir=${RIGROLL_LINUX_TEST_DIR:-/tmp/rigroll-linux-test}
lock=$dir/lock
mkdir -p "$dir"
# One series at a time. The lock names its process, so a killed one holds nothing.
if ! mkdir "$lock" 2>/dev/null; then
	other=$(cat "$lock/pid" 2>/dev/null || true)
	if [ -n "$other" ] && kill -0 "$other" 2>/dev/null; then
		echo "linux-test: another series is running (process $other). Only one container runs at a time." >&2
		exit 1
	fi
fi
echo $$ >"$lock/pid"
out=$dir/$(date +%Y%m%d-%H%M%S)-$$
mkdir "$out"
cleanup() {
	if [ -f "$out/cid" ]; then
		docker rm -f "$(cat "$out/cid")" >/dev/null 2>&1 || true
	fi
	rm -rf "$lock" "$out/cid" "$out/src.tar"
}
trap cleanup EXIT
trap 'exit 130' INT TERM HUP
if [ -n "$(docker ps -aq -f "name=^$name\$")" ]; then
	echo "linux-test: a container named $name is still there. Remove it: docker rm -f $name" >&2
	exit 1
fi

# Copied once, so an edit during the series does not reach a later run.
source_tar "$out/src.tar"

# As .github/workflows/ci.yml does: the vets, then the tests.
inside='
	set -eu
	mkdir rig-roll
	tar -xf - -C rig-roll
	cd rig-roll
	go vet ./...
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go vet ./...
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go vet ./...
	# Other load beside the tests, one loop for each processor.
	while :; do :; done &
	while :; do :; done &
	export GITHUB_STEP_SUMMARY=/tmp/summary
	: >/tmp/summary
	code=0
	go test -count=1 -timeout 30m -p 4 "$@" || code=$?
	cat /tmp/summary
	exit $code
'

# The tests that failed in one log, a line each: package and name. go test
# prints a package'"'"'s output and then its line, so a FAIL above that line is
# that package'"'"'s; one in the output of a package that passed is not.
failures() {
	awk -F '\t' '
		/^ *--- FAIL: / {
			sub(/^ *--- FAIL: /, "")
			sub(/ \([0-9.]+s\)$/, "")
			names[$0] = 1
			next
		}
		/^(ok  |FAIL)\t/ {
			pkg = $2
			sub(/ \[.*/, "", pkg)
			found = 0
			for (n in names) {
				if ($1 == "FAIL") print pkg " " n
				found = 1
				delete names[n]
			}
			if ($1 == "FAIL" && !found) print pkg " (no test named: a panic, the time limit, a failed build or the guard)"
		}
		END { for (n in names) print "? " n }
	' "$1"
}

failed=0
n=1
while [ "$n" -le "$runs" ]; do
	log=$out/run-$n.log
	start=$(date +%s)
	rm -f "$out/cid"
	# In the background, so a signal reaches the trap at once, not after the run.
	docker run --rm -i --init --name "$name" --cidfile "$out/cid" --cpuset-cpus=0,1 \
		-e RIGROLL_TEST_PROCS=2 -e RIGROLL_TEST_SLOTS=2 -e RIGROLL_TEST_CAP=25 \
		"$image" sh -c "$inside" linux-test "$@" <"$out/src.tar" >"$log" 2>&1 &
	code=0
	wait $! || code=$?
	took=$(($(date +%s) - start))
	if [ "$code" -eq 0 ]; then
		echo "run $n of $runs: passed (${took}s)"
	else
		failed=$((failed + 1))
		failures "$log" | sort -u >"$out/run-$n.failed"
		if [ ! -s "$out/run-$n.failed" ]; then
			echo "(no package failed: go vet or Docker did, see the log)" >"$out/run-$n.failed"
		fi
		echo "run $n of $runs: FAILED (${took}s), $log"
		sed 's/^/    /' "$out/run-$n.failed"
	fi
	# What GitHub would only name: tests over the limit in seconds.
	sed -n 's/^- \(.*RIGROLL_TEST_CAP.*\)/    over the limit: \1/p' "$log"
	n=$((n + 1))
done

echo
if [ "$failed" -eq 0 ]; then
	echo "linux-test: $runs of $runs runs passed. Logs: $out"
	exit 0
fi
echo "linux-test: $failed of $runs runs failed. In how many runs each test failed:"
cat "$out"/run-*.failed | sort | uniq -c | sort -rn | awk -v runs="$runs" '{
	count = $1
	sub(/^ *[0-9]+ /, "")
	print "  " count " of " runs "  " $0
}'
echo "Logs: $out"
exit 1
