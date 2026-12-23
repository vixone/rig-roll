#!/bin/sh
# release.sh builds rig-roll for macOS and Linux, on Intel and ARM,
# into dist/. Nothing is published. Release binaries have no "Build and
# restart": they do not know where their source is. Windows runs the
# Docker image (see README).
set -eu
cd "$(dirname "$0")/.."
rm -rf dist
mkdir -p dist
echo "Building rig-roll into dist/"
for os in darwin linux; do
	for arch in amd64 arm64; do
		out="dist/rig-roll-$os-$arch"
		CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X rigroll/internal/update.readyMade=1" -o "$out" .
		echo "  $out"
	done
done
cp NOTICES.md dist/
echo "  dist/NOTICES.md"
cd dist
if command -v sha256sum >/dev/null 2>&1; then
	sha256sum rig-roll-* > SHA256SUMS
else
	shasum -a 256 rig-roll-* > SHA256SUMS
fi
echo "  dist/SHA256SUMS"
host="./rig-roll-$(go env GOHOSTOS)-$(go env GOHOSTARCH)"
if [ -x "$host" ]; then
	echo "Done: rig-roll $("$host" version)."
else
	echo "Done."
fi
