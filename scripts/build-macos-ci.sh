#!/usr/bin/env bash
set -euo pipefail

# Keep Go and the Wails CLI native to the runner. The compile task sets
# GOARCH for go build, which also passes the target -arch to Apple Clang.
arch="${1:?target architecture is required}"
channel="${2:-main}"
if [[ "$arch" != arm64 ]]; then
  echo "Expected an Apple Silicon target, got $arch" >&2
  exit 1
fi
SDKROOT="$(xcrun --sdk macosx --show-sdk-path)"
CC="$(xcrun --sdk macosx --find clang)"
CXX="$(xcrun --sdk macosx --find clang++)"
export SDKROOT CC CXX
echo "Building darwin/$arch on $(uname -m) with $(go version)"
wails3 task build GOOS=darwin ARCH="$arch" TARGET_ARCH="$arch" TARGET_OS=darwin \
  BUILD_COMMIT="${GITHUB_SHA:?missing build commit}" BUILD_CHANNEL="$channel" SKIP_FRONTEND=true

app=build/bin/ding-ssh.app
actual="$(lipo -archs "$app/Contents/MacOS/ding-ssh")"
if [[ "$actual" != "$arch" ]]; then
  echo "Expected $arch, got $actual" >&2
  exit 1
fi
codesign --verify --deep --strict --verbose=1 "$app"
