#!/bin/sh
# A simulated server in Docker, for trying rig-roll server setup where there is
# no rented one. It uses its own container, image, key, ports and rig-roll home,
# so the owner's rig-roll is not touched.
#
#   up [BASE]   start a fresh server (BASE: ubuntu:24.04, or debian:bookworm)
#   rig-roll …  run this checkout's rig-roll with the trial's own home, e.g.
#               sim.sh rig-roll server setup sim   (the server's options are added)
#   standin [SECONDS]
#               after setup: give the server a stand-in model that needs no
#               sign-in and answers after SECONDS, and make it every member's
#   ssh [CMD]   a shell, or a command, on the server
#   reboot      restart the server, as a reboot does
#   down        remove the server, its image and the trial's home
set -eu
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
dir=${RIGROLL_SIM_DIR:-$HOME/.cache/rigroll-sim}
name=${RIGROLL_SIM_NAME:-rigroll-sim-server}
ssh_port=${RIGROLL_SIM_SSH_PORT:-2231}
hub_port=${RIGROLL_SIM_HUB_PORT:-4712}

on() {
	ssh -i "$dir/key" -o IdentitiesOnly=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null \
		-o LogLevel=ERROR -o ConnectTimeout=5 -p "$ssh_port" root@127.0.0.1 "$@"
}

# The trial's own rig-roll: built from this checkout, so that it can build the
# server's, with a home and a port of its own.
mine() {
	mkdir -p "$dir"
	(cd "$repo" && go build -o "$dir/rig-roll" .)
	export RIGROLL_HOME="$dir/home"
	unset RIGROLL_URL RIGROLL_TOKEN RIGROLL_SOURCE
}

case "${1:-}" in
up)
	mkdir -p "$dir"
	[ -f "$dir/key" ] || ssh-keygen -q -t ed25519 -N '' -f "$dir/key"
	docker build -q --build-arg BASE="${2:-ubuntu:24.04}" -t "$name" "$here"
	docker rm -f "$name" >/dev/null 2>&1 || true
	docker run -d --name "$name" --hostname sim-server --privileged --cgroupns=private \
		--tmpfs /run --tmpfs /run/lock -p "127.0.0.1:$ssh_port:22" "$name" >/dev/null
	docker exec -i "$name" sh -c 'mkdir -p -m 700 /root/.ssh && cat >/root/.ssh/authorized_keys' <"$dir/key.pub"
	for _ in $(seq 60); do on true 2>/dev/null && break; sleep 0.5; done
	on true
	echo "The simulated server runs. Set rig-roll up on it with: $0 rig-roll server setup sim"
	;;
rig-roll)
	shift
	mine
	if [ "${1:-} ${2:-}" = "server setup" ]; then
		"$dir/rig-roll" up --port "$hub_port" --no-open
		exec "$dir/rig-roll" server setup root@127.0.0.1 --port "$ssh_port" --key-file "$dir/key" --name "${3:-sim}"
	fi
	if [ "${1:-}" = up ]; then shift; exec "$dir/rig-roll" up --port "$hub_port" "$@"; fi
	exec "$dir/rig-roll" "$@"
	;;
standin)
	arch=$(docker version -f '{{.Server.Arch}}')
	(cd "$repo" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -o "$dir/standin" ./scripts/dockertest/standin)
	docker cp "$dir/standin" "$name":/usr/local/bin/standin
	on "cat >/etc/systemd/system/standin.service <<UNIT
[Service]
ExecStart=/usr/local/bin/standin -delay ${2:-0}s
Restart=always
[Install]
WantedBy=multi-user.target
UNIT
mkdir -p /etc/systemd/system/rig-roll.service.d
cat >/etc/systemd/system/rig-roll.service.d/standin.conf <<UNIT
[Service]
ExecStart=
ExecStart=/opt/rig-roll/bin/rig-roll serve --port 4600 --model standin/stand-in
UNIT
cat >/home/rigroll/.rig-roll/pi-agent/models.json <<'JSON'
{\"providers\": {\"standin\": {\"baseUrl\": \"http://127.0.0.1:4700/v1\", \"api\": \"openai-completions\", \"apiKey\": \"dummy\", \"models\": [{\"id\": \"stand-in\"}]}}}
JSON
chown rigroll:rigroll /home/rigroll/.rig-roll/pi-agent/models.json
systemctl daemon-reload && systemctl enable standin && systemctl restart standin rig-roll"
	echo "The stand-in model is every member's model now."
	;;
ssh)
	shift
	on -t "$@"
	;;
reboot)
	docker restart -t 100 "$name" >/dev/null
	for _ in $(seq 60); do on true 2>/dev/null && break; sleep 0.5; done
	on uptime
	;;
down)
	if [ -x "$dir/rig-roll" ]; then RIGROLL_HOME="$dir/home" RIGROLL_URL= "$dir/rig-roll" stop || true; fi
	docker rm -f "$name" >/dev/null 2>&1 || true
	docker rmi "$name" >/dev/null 2>&1 || true
	rm -rf "$dir"
	echo "The simulated server is gone."
	;;
*)
	sed -n '2,17p' "$0"
	exit 1
	;;
esac
