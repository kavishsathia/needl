#!/bin/sh
# Builds needl for Linux, Macs and Windows into dist/. Needs only Go.
#
#     sh build.sh
set -eu
cd "$(dirname "$0")"
version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
mkdir -p dist
for target in linux/amd64 darwin/arm64 darwin/amd64 windows/amd64; do
  os=${target%/*} arch=${target#*/}
  out=dist/needl-$os-$arch
  [ "$os" = windows ] && out=$out.exe
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X github.com/kavishsathia/needl/internal/cli.Version=$version" -o "$out" .
  echo "$out"
done
