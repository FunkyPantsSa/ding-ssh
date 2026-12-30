#!/usr/bin/env bash
# Compile the Swift Secure Enclave bridge into the app with the same target
# as Go, including the Intel -> Apple Silicon CI build. No runtime helper.
set -euo pipefail
arch="${GOARCH:-$(go env GOARCH)}"
case "$arch" in
  amd64) arch=x86_64 ;;
  arm64) ;;
  *) echo "Unsupported macOS architecture: $arch" >&2; exit 1 ;;
esac
swiftc="$(xcrun --find swiftc)"
tools="$(dirname "$swiftc")/.."
out="$PWD/build/bin/deviceauth/$arch"
mkdir -p "$out"
flags=(-target "$arch-apple-macosx12.0" -sdk "${SDKROOT:-$(xcrun --sdk macosx --show-sdk-path)}")
# Some in-place Command Line Tools updates leave duplicate SwiftBridging
# module maps. Hide one duplicate for this compilation, never edit Xcode.
headers="$tools/include/swift"
if [[ -f "$headers/module.modulemap" && -f "$headers/bridging.modulemap" ]] &&
   grep -q '^module SwiftBridging ' "$headers/module.modulemap" &&
   grep -q '^module SwiftBridging ' "$headers/bridging.modulemap"; then
  headers="$(cd "$headers" && pwd -P)"
  : > "$out/empty"
  printf '{"version":0,"roots":[{"type":"file","name":"%s/bridging.modulemap","external-contents":"%s/empty"}]}' \
    "$headers" "$out" > "$out/modules.json"
  flags+=(-vfsoverlay "$out/modules.json")
fi
"$swiftc" "${flags[@]}" \
  -parse-as-library -O -module-name DingDeviceAuth -emit-library -static \
  internal/deviceauth/DeviceAuth.swift -o "$out/libdingdeviceauth.a"
export CGO_LDFLAGS="${CGO_LDFLAGS:-} \"-L$out\" \"-L$tools/lib/swift/macosx\""
exec "$@"
