#!/usr/bin/env bash
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
VERSION=${APP_VERSION:?APP_VERSION is required, for example APP_VERSION=0.0.0-dev}
DIST="$ROOT/build/packages/server"
BIN_DIR="$ROOT/build/server/bin"

cd "$ROOT"
# The web build is embedded by server_main.go. Reuse an existing dependency
# install when present, or use the frontend artifact downloaded by CI.
if [[ "${SKIP_FRONTEND:-false}" == "true" ]]; then
  if [[ ! -s frontend/dist/index.html ]]; then
    echo "SKIP_FRONTEND=true requires frontend/dist/index.html; build or download the frontend first." >&2
    exit 1
  fi
else
  if [[ ! -d frontend/node_modules ]]; then
    npm --prefix frontend ci
  fi
  npm --prefix frontend run build
fi

STAGE_ROOT=$(mktemp -d "${TMPDIR:-/tmp}/ding-ssh-server-package.XXXXXX")
trap 'rm -rf "$STAGE_ROOT"' EXIT
mkdir -p "$DIST" "$BIN_DIR"

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

binary="$BIN_DIR/ding-ssh-server-linux-amd64"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
  -tags server,production -trimpath \
  -o "$binary" .

stage="$STAGE_ROOT/ding-ssh-server-$VERSION-linux-amd64"
mkdir -p "$stage"
install -m 0755 "$binary" "$stage/ding-ssh-server"
install -m 0644 "$ROOT/build/server/README-server.md" "$stage/README-server.md"
install -m 0644 "$ROOT/build/server/ding-ssh-server.service" "$stage/ding-ssh-server.service"
install -m 0644 "$ROOT/LICENSE" "$stage/LICENSE"

archive="$DIST/ding-ssh-server-$VERSION-linux-amd64.tar.gz"
COPYFILE_DISABLE=1 tar -C "$STAGE_ROOT" -czf "$archive" "$(basename "$stage")"
printf '%s  %s\n' "$(sha256 "$archive")" "$(basename "$archive")" > "$DIST/SHA256SUMS.txt"

echo "Server packages written to $DIST"
