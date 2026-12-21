#!/bin/sh
# Runs rig-roll's tests in a Linux container, as a normal user, with Node.
#
#   scripts/linux-test.sh                    go test ./...
#   scripts/linux-test.sh -count=20 -run X ./internal/factory
#
# Needs Docker. Run it from the top folder of the repository.
set -eu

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
docker build -q -t "$image" - >/dev/null <<EOF
FROM golang:$go_version
COPY --from=node:22-bookworm-slim /usr/local/bin/node /usr/local/bin/node
RUN apt-get update -qq && apt-get install -qq -y git >/dev/null && rm -rf /var/lib/apt/lists/* \
 && useradd -m tester
USER tester
ENV GOFLAGS=-mod=mod GOTOOLCHAIN=local
WORKDIR /home/tester
EOF

if [ $# -eq 0 ]; then
	set -- ./...
fi

# The source is mounted read-only and copied, without .git and rig-roll's
# own working folders, to a folder the normal user owns.
docker run --rm -v "$PWD":/src:ro "$image" sh -c '
	set -eu
	mkdir rig-roll
	tar -C /src --exclude=./.git --exclude=./.rig-roll --exclude=./.testhub --exclude=./dist -cf - . | tar -C rig-roll -xf -
	cd rig-roll
	git config --global user.email tester@example.com
	git config --global user.name tester
	node --version
	go test "$@"
' linux-test "$@"
