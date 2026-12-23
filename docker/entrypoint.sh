#!/bin/sh
# The container's first process under tini. It runs rig-roll and stays when
# rig-roll restarts on a new build: rig-roll then ends with code 75, and it
# is started again here, in the same container. Any other end, or a stop
# signal, ends the container.
set -u

bin=/usr/local/bin/rig-roll
if [ -n "${RIGROLL_SOURCE:-}" ]; then
	# The development way: rig-roll's checkout is mounted at RIGROLL_SOURCE
	# and the binary lives on a volume, so a rebuilt rig-roll is the one
	# that runs after docker compose down and up. A new image (up --build)
	# brings its own build, which then replaces it.
	bin=$HOME/bin/rig-roll
	if [ ! -x "$bin" ] || ! cmp -s /usr/local/bin/rig-roll "$HOME/bin/rig-roll.image"; then
		cp /usr/local/bin/rig-roll "$HOME/bin/rig-roll.image"
		cp /usr/local/bin/rig-roll "$bin"
		echo "rig-roll-docker: using the image's build of rig-roll"
	fi
fi

# Members commit in the task worktrees; give git a name when none is set. The
# home folder is kept, so a name given now replaces the one kept there.
if [ -n "${RIGROLL_GIT_NAME:-}" ] || ! git config --global user.name >/dev/null 2>&1; then
	git config --global user.name "${RIGROLL_GIT_NAME:-rig-roll}"
fi
if [ -n "${RIGROLL_GIT_EMAIL:-}" ] || ! git config --global user.email >/dev/null 2>&1; then
	git config --global user.email "${RIGROLL_GIT_EMAIL:-rig-roll@localhost}"
fi

# A server file left by the last container points at a process that is gone.
rm -f "${RIGROLL_HOME:-$HOME/.rig-roll}/server.json"

export RIGROLL_SUPERVISED=1
child=
stop() {
	if [ -n "$child" ]; then
		kill -TERM "$child" 2>/dev/null
		wait "$child"
	fi
	exit 0
}
trap stop TERM INT
# The owner's own command, for what installs into the home folder. It runs as
# a child, so that a stop reaches it.
if [ -n "${RIGROLL_SETUP:-}" ]; then
	echo "rig-roll-docker: running RIGROLL_SETUP"
	sh -c "$RIGROLL_SETUP" &
	child=$!
	wait "$child" || echo "rig-roll-docker: RIGROLL_SETUP failed (exit $?); rig-roll starts all the same"
	child=
fi
while :; do
	"$bin" "$@" &
	child=$!
	wait "$child"
	code=$?
	child=
	if [ "$code" -ne 75 ]; then
		exit "$code"
	fi
	echo "rig-roll-docker: starting rig-roll again on the new build"
done
