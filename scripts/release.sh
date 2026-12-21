#!/bin/sh
# release.sh builds rig-roll for macOS, Linux and Windows, on Intel and ARM,
# into dist/. Nothing is published. Release binaries have no "Build and
# restart": they do not know where their source is.
set -eu
cd "$(dirname "$0")/.."
version=$(git describe --always --dirty 2>/dev/null || echo unknown)
rm -rf dist
mkdir -p dist
echo "Building rig-roll $version into dist/"
for os in darwin linux windows; do
	for arch in amd64 arm64; do
		out="dist/rig-roll-$os-$arch"
		[ "$os" = windows ] && out="$out.exe"
		CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w" -o "$out" .
		echo "  $out"
	done
done
cd dist
if command -v sha256sum >/dev/null 2>&1; then
	sha256sum rig-roll-* > SHA256SUMS
else
	shasum -a 256 rig-roll-* > SHA256SUMS
fi
echo "  dist/SHA256SUMS"
echo "Done."
