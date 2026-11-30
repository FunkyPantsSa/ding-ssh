#!/usr/bin/env bash
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
VERSION=${APP_VERSION:?APP_VERSION is required, for example APP_VERSION=0.0.0-dev}
DIST=${SERVER_DIST_DIR:-"$ROOT/build/packages"}
ARCHES=${SERVER_ARCHES:-"amd64 arm64"}
STAGE_ROOT=$(mktemp -d "${TMPDIR:-/tmp}/ding-ssh-server-package.XXXXXX")
trap 'rm -rf "$STAGE_ROOT"' EXIT

cd "$ROOT"
mkdir -p "$DIST" "$ROOT/build/bin"
: > "$DIST/SHA256SUMS.txt"

# The web build is embedded by server_main.go. Reuse an existing dependency
# install when present, but keep this script usable from a clean checkout.
if [[ ! -d frontend/node_modules ]]; then
  npm --prefix frontend ci
fi
npm --prefix frontend run build

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

for arch in $ARCHES; do
  case "$arch" in
    amd64|arm64) ;;
    *) echo "unsupported SERVER_ARCHES entry: $arch" >&2; exit 2 ;;
  esac

  binary="$ROOT/build/bin/ding-ssh-server-linux-$arch"
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build \
    -tags server,production -trimpath \
    -o "$binary" .

  stage="$STAGE_ROOT/ding-ssh-server-$VERSION-linux-$arch"
  mkdir -p "$stage"
  install -m 0755 "$binary" "$stage/ding-ssh-server"
  install -m 0644 "$ROOT/build/server/README-server.md" "$stage/README-server.md"
  install -m 0644 "$ROOT/build/server/ding-ssh-server.service" "$stage/ding-ssh-server.service"
  install -m 0644 "$ROOT/LICENSE" "$stage/LICENSE"

  archive="$DIST/ding-ssh-server-$VERSION-linux-$arch.tar.gz"
  tar -C "$STAGE_ROOT" -czf "$archive" "$(basename "$stage")"
  printf '%s  %s\n' "$(sha256 "$archive")" "$(basename "$archive")" >> "$DIST/SHA256SUMS.txt"
done

echo "Server packages written to $DIST"
