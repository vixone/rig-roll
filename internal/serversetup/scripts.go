package serversetup

import "strings"

// What setup installs beside rig-roll. Pi and playwright-cli are the
// Dockerfile's (a test holds them to it).
const (
	NodeVersion       = "22.24.0"
	GoVersion         = "1.27.5"
	PiVersion         = "1.11.0"
	PlaywrightVersion = "0.1.26"
	packages          = "git openssh-client ca-certificates less procps ripgrep fd-find python3-pip python3-venv build-essential make curl xz-utils sudo"
)

// The sha256 of each download, by the server's architecture.
var (
	nodeFiles = map[string][2]string{
		"amd64": {"x64", "d97f6cf3dcda8aac8401ffc168b0e6b6debb387a10816752e40e4bc88de33fa2"},
		"arm64": {"arm64", "2c80687029b236cb3db838be270e061391b6cee0bf32ac9aa303a3f15c405152"},
	}
	goSums = map[string]string{
		"amd64": "174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91",
		"arm64": "6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb",
	}
)

// marker is in every file setup writes outside /opt/rig-roll, so that remove
// takes away only its own.
const marker = "rig-roll server setup"

// checkScript only reads.
const checkScript = `. /etc/os-release
echo "id=$ID"
echo "name=$PRETTY_NAME"
echo "arch=$(uname -m)"
[ -d /run/systemd/system ] && echo systemd=yes
u=$(id -u)
echo "uid=$u"
[ "$u" = 0 ] || { sudo -n true 2>/dev/null && echo sudo=yes; }
echo "free=$(df -Pk / | awk 'NR==2{print int($4/1024)}')"
[ -f /etc/systemd/system/rig-roll.service ] && echo installed=yes
[ -d /opt/rig-roll ] && echo ours=yes
id rigroll >/dev/null 2>&1 && echo user=yes
for f in /usr/local/bin/rig-roll /usr/local/bin/pi; do
	[ -e "$f" ] && ! grep -q '` + marker + `' "$f" 2>/dev/null && echo "taken=$f"
done
command -v ss >/dev/null && ss -Hltn 'sport = :4600' | grep -q . && echo port=taken
true`

// A step is one named part of the setup. Its script can be run again: it
// skips or repeats what is there.
type step struct{ name, script string }

const packagesScript = `export DEBIAN_FRONTEND=noninteractive
# A fresh server may still be installing its own updates.
if command -v cloud-init >/dev/null; then cloud-init status --wait >/dev/null 2>&1 || true; fi
mkdir -p /opt/rig-roll/bin
echo 'DPkg::Lock::Timeout "600";' >/opt/rig-roll/apt.conf
export APT_CONFIG=/opt/rig-roll/apt.conf
# dpkg does not wait for the lock as apt-get does, so it is tried again.
n=0
until dpkg --configure -a; do
	n=$((n+1))
	[ $n -lt 60 ]
	sleep 10
done
apt-get update
apt-get install -y --no-install-recommends ` + packages + `
ln -sfn /usr/bin/fdfind /opt/rig-roll/bin/fd`

// fetch downloads an archive, checks its sha256 and puts what it holds in a
// folder, which is there whole or not at all.
const fetch = `fetch() {
	f=$(mktemp)
	curl -fsSL --retry 3 -o "$f" "$1"
	echo "$2  $f" | sha256sum -c - >/dev/null
	rm -rf "$3.new"
	mkdir -p "$3.new"
	tar -xf "$f" --strip-components=1 -C "$3.new"
	rm -rf "$3" "$f"
	mv "$3.new" "$3"
}
`

const nodeScript = fetch + `if [ "$(/opt/rig-roll/node/bin/node --version 2>/dev/null)" != v@NODE@ ]; then
	fetch https://nodejs.org/dist/v@NODE@/node-v@NODE@-linux-@NODEARCH@.tar.xz @NODESUM@ /opt/rig-roll/node
fi`

const goScript = fetch + `if [ "$(head -n1 /opt/rig-roll/go/VERSION 2>/dev/null)" != go@GO@ ]; then
	fetch https://go.dev/dl/go@GO@.linux-@ARCH@.tar.gz @GOSUM@ /opt/rig-roll/go
fi`

const piScript = `done=/opt/rig-roll/installed-pi-@PI@-@PLAYWRIGHT@
if [ ! -f "$done" ]; then
	export PATH=/opt/rig-roll/node/bin:$PATH
	npm install -g --prefix /opt/rig-roll/npm --cache /opt/rig-roll/npm-cache --ignore-scripts @earendil-works/pi-coding-agent@@PI@ @playwright/cli@@PLAYWRIGHT@
	rm -rf /opt/rig-roll/npm-cache /opt/rig-roll/installed-pi-*
	touch "$done"
fi`

const chromiumScript = `export PATH=/opt/rig-roll/node/bin:$PATH PLAYWRIGHT_BROWSERS_PATH=/opt/rig-roll/playwright
export DEBIAN_FRONTEND=noninteractive APT_CONFIG=/opt/rig-roll/apt.conf
cd /opt/rig-roll
/opt/rig-roll/npm/bin/playwright-cli install-browser chromium --with-deps
chmod -R a+rX /opt/rig-roll/playwright`

// A name and e-mail already there stay.
const userScript = `id rigroll >/dev/null 2>&1 || useradd --create-home --user-group --shell /bin/bash rigroll
cd /home/rigroll
as() { runuser -u rigroll -- env HOME=/home/rigroll "$@"; }
as git config --global user.name >/dev/null || as git config --global user.name @GITNAME@
as git config --global user.email >/dev/null || as git config --global user.email @GITEMAIL@`

// The binary comes on stdin. It replaces the old one only when it came whole
// and runs here.
const binaryScript = `new=/opt/rig-roll/bin/rig-roll.new
cat >"$new"
echo "@SUM@  $new" | sha256sum -c - >/dev/null
chmod 755 "$new"
"$new" version
mv "$new" /opt/rig-roll/bin/rig-roll`

// The service's environment is the Docker image's, and the commands in
// /usr/local/bin run as its user with the same one, so that the sign-in
// command the page shows works as root.
const serviceScript = `cat >/opt/rig-roll/env <<'EOF'
HOME=/home/rigroll
LANG=C.UTF-8
RIGROLL_HOME=/home/rigroll/.rig-roll
RIGROLL_SUPERVISED=1
PLAYWRIGHT_BROWSERS_PATH=/opt/rig-roll/playwright
PLAYWRIGHT_MCP_BROWSER=chromium
GOPATH=/home/rigroll/go
NPM_CONFIG_PREFIX=/home/rigroll/.local
PIP_BREAK_SYSTEM_PACKAGES=1
PATH=/opt/rig-roll/bin:/opt/rig-roll/go/bin:/opt/rig-roll/node/bin:/opt/rig-roll/npm/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/home/rigroll/.cargo/bin:/home/rigroll/.local/bin:/home/rigroll/go/bin
EOF
command_for() {
	cat >"/usr/local/bin/$1" <<EOF
#!/bin/sh
# Written by ` + marker + `: it runs $1 as the user rigroll, as the service does.
if [ "\$(id -un)" != rigroll ]; then
	[ "\$(id -u)" = 0 ] && exec runuser -u rigroll -- "\$0" "\$@"
	exec sudo -u rigroll "\$0" "\$@"
fi
set -a; . /opt/rig-roll/env; set +a
{ [ -r . ] && [ -x . ]; } || cd "\$HOME"
exec $2 "\$@"
EOF
	chmod 755 "/usr/local/bin/$1"
}
command_for rig-roll /opt/rig-roll/bin/rig-roll
command_for pi /opt/rig-roll/npm/bin/pi
cat >/etc/systemd/system/rig-roll.service <<'EOF'
# Written by ` + marker + `.
[Unit]
Description=rig-roll
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
User=rigroll
WorkingDirectory=/home/rigroll
EnvironmentFile=/opt/rig-roll/env
ExecStart=/opt/rig-roll/bin/rig-roll serve --port 4600
Restart=always
RestartSec=2
# A stop asks rig-roll alone, which stops its members in order. A member's
# command that runs out of memory does not take rig-roll with it.
KillMode=mixed
OOMPolicy=continue
TimeoutStopSec=90

[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable rig-roll
systemctl restart rig-roll
for i in $(seq 60); do
	sleep 1
	curl -fsS -o /dev/null http://127.0.0.1:4600/ 2>/dev/null && exit 0
done
journalctl -u rig-roll -n 20 --no-pager
echo "rig-roll does not answer on the server."
exit 1`

// removeScript takes /opt/rig-roll last: it says the rest is setup's own, so
// that a remove that failed can be run again.
const removeScript = `systemctl disable --now rig-roll 2>/dev/null || true
rm -f /etc/systemd/system/rig-roll.service
systemctl daemon-reload
for f in /usr/local/bin/rig-roll /usr/local/bin/pi; do
	if grep -q '` + marker + `' "$f" 2>/dev/null; then rm -f "$f"; fi
done
if id rigroll >/dev/null 2>&1; then
	pkill -KILL -u rigroll && sleep 1 || true
	userdel -r rigroll
fi
rm -rf /opt/rig-roll`

// steps are the setup's, for a server of arch. sum is the sha256 of the
// rig-roll that goes there.
func steps(arch, gitName, gitEmail, sum string) []step {
	r := strings.NewReplacer(
		"@NODE@", NodeVersion, "@NODEARCH@", nodeFiles[arch][0], "@NODESUM@", nodeFiles[arch][1],
		"@GO@", GoVersion, "@ARCH@", arch, "@GOSUM@", goSums[arch],
		"@PI@", PiVersion, "@PLAYWRIGHT@", PlaywrightVersion,
		"@GITNAME@", quote(gitName), "@GITEMAIL@", quote(gitEmail), "@SUM@", sum)
	out := []step{
		{"Debian packages", packagesScript},
		{"Node", nodeScript},
		{"Go", goScript},
		{"Pi and playwright-cli", piScript},
		{"Chromium", chromiumScript},
		{"the user rigroll", userScript},
		{binaryStep, binaryScript},
		{"the service", serviceScript},
	}
	for i := range out {
		out[i].script = r.Replace(out[i].script)
	}
	return out
}

const binaryStep = "rig-roll"

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
