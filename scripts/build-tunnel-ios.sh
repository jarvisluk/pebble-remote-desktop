#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT_BASE="$ROOT/build/mobile/ios"
IOS_UNIVERSAL_SIM="${IOS_UNIVERSAL_SIM:-1}"

if command -v shasum >/dev/null 2>&1; then
  SHA256_CMD=(shasum -a 256)
else
  SHA256_CMD=(sha256sum)
fi

compute_hash() {
  (
    cd "$ROOT"
    printf '%s\n%s\n%s\nIOS_UNIVERSAL_SIM=%s\n' "$(go version)" "$IOS_SDK" "$SIM_SDK" "$IOS_UNIVERSAL_SIM"
    find cmd/libpebbletunnel -type f -name '*.go' -print0 \
      | LC_ALL=C sort -z \
      | xargs -0 "${SHA256_CMD[@]}"
    "${SHA256_CMD[@]}" go.mod go.sum scripts/build-tunnel-ios.sh
  ) | "${SHA256_CMD[@]}" | awk '{print $1}'
}

IOS_SDK="$(xcrun --sdk iphoneos --show-sdk-path)"
SIM_SDK="$(xcrun --sdk iphonesimulator --show-sdk-path)"
HASH_FILE="$OUT_BASE/.build-hash"
BUILD_HASH="$(compute_hash)"

if [ "${FORCE_TUNNEL_REBUILD:-0}" != "1" ] && [ -f "$HASH_FILE" ] && [ "$(cat "$HASH_FILE")" = "$BUILD_HASH" ] \
  && [ -f "$OUT_BASE/PebbleTunnel.xcframework/Info.plist" ]; then
  echo "iOS tunnel up-to-date (hash ${BUILD_HASH:0:12}), skipped rebuild."
  exit 0
fi

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
CLANG="$(xcrun --find clang)"
mkdir -p "$WORK/device/headers" "$WORK/sim-arm64" "$WORK/sim-amd64" "$WORK/sim/headers" "$OUT_BASE"

GO_JOBS="${PEBBLE_GO_JOBS:-}"
BUILD_NICE="${PEBBLE_BUILD_NICE:-0}"
build_slice() {
  local goarch="$1" sdk="$2" target="$3" dir="$4"
  local -a go_cmd=(go build)
  if [ -n "$GO_JOBS" ]; then
    go_cmd+=(-p "$GO_JOBS")
  fi
  go_cmd+=(-trimpath -ldflags="-s -w" -buildmode=c-archive -o "$dir/libpebbletunnel.a" "$ROOT/cmd/libpebbletunnel")
  if [ "$BUILD_NICE" != "0" ] && command -v nice >/dev/null 2>&1; then
    CGO_ENABLED=1 GOOS=ios GOARCH="$goarch" CC="$CLANG" \
      CGO_CFLAGS="-isysroot $sdk -target $target" \
      CGO_LDFLAGS="-isysroot $sdk -target $target" \
      nice -n "$BUILD_NICE" "${go_cmd[@]}"
  else
    CGO_ENABLED=1 GOOS=ios GOARCH="$goarch" CC="$CLANG" \
      CGO_CFLAGS="-isysroot $sdk -target $target" \
      CGO_LDFLAGS="-isysroot $sdk -target $target" \
      "${go_cmd[@]}"
  fi
}

write_modulemap() {
  local hdr_dir="$1"
  cat > "$hdr_dir/module.modulemap" <<'EOF'
module PebbleTunnelC {
  header "libpebbletunnel.h"
  export *
}
EOF
}

build_slice arm64 "$IOS_SDK" "arm64-apple-ios16.0" "$WORK/device" &
pid_dev=$!
build_slice arm64 "$SIM_SDK" "arm64-apple-ios16.0-simulator" "$WORK/sim-arm64" &
pid_sim_arm64=$!
if [ "$IOS_UNIVERSAL_SIM" = "1" ]; then
  build_slice amd64 "$SIM_SDK" "x86_64-apple-ios16.0-simulator" "$WORK/sim-amd64" &
  pid_sim_amd64=$!
fi

wait "$pid_dev"
wait "$pid_sim_arm64"
if [ "$IOS_UNIVERSAL_SIM" = "1" ]; then
  wait "$pid_sim_amd64"
fi

mv "$WORK/device/libpebbletunnel.h" "$WORK/device/headers/libpebbletunnel.h"
write_modulemap "$WORK/device/headers"

if [ "$IOS_UNIVERSAL_SIM" = "1" ]; then
  lipo -create "$WORK/sim-arm64/libpebbletunnel.a" "$WORK/sim-amd64/libpebbletunnel.a" -output "$WORK/sim/libpebbletunnel.a"
else
  mv "$WORK/sim-arm64/libpebbletunnel.a" "$WORK/sim/libpebbletunnel.a"
fi
mv "$WORK/sim-arm64/libpebbletunnel.h" "$WORK/sim/headers/libpebbletunnel.h"
write_modulemap "$WORK/sim/headers"

rm -rf "$OUT_BASE/PebbleTunnel.xcframework"
xcodebuild -create-xcframework \
  -library "$WORK/device/libpebbletunnel.a" -headers "$WORK/device/headers" \
  -library "$WORK/sim/libpebbletunnel.a" -headers "$WORK/sim/headers" \
  -output "$OUT_BASE/PebbleTunnel.xcframework"

printf '%s\n' "$BUILD_HASH" > "$HASH_FILE"
echo "Built $OUT_BASE/PebbleTunnel.xcframework"
