#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
NDK="${ANDROID_NDK_HOME:-${ANDROID_NDK_ROOT:-}}"
if [ -z "$NDK" ]; then
  echo "ERROR: ANDROID_NDK_HOME / ANDROID_NDK_ROOT is not set." >&2
  exit 1
fi

HOST_TAG="darwin-arm64"
case "$(uname -s)-$(uname -m)" in
  Darwin-x86_64) HOST_TAG="darwin-x86_64" ;;
  Linux-x86_64)  HOST_TAG="linux-x86_64" ;;
  Linux-aarch64) HOST_TAG="linux-arm64" ;;
esac
if [ ! -d "$NDK/toolchains/llvm/prebuilt/$HOST_TAG/bin" ] && [ -d "$NDK/toolchains/llvm/prebuilt/darwin-x86_64/bin" ]; then
  HOST_TAG="darwin-x86_64"
fi

TOOLCHAIN="$NDK/toolchains/llvm/prebuilt/$HOST_TAG/bin"
API_LEVEL="${ANDROID_API_LEVEL:-24}"
OUT_BASE="$ROOT/apps/android/app/src/main/jniLibs"

build_abi() {
  local abi="$1" goarch="$2" cc="$3"
  local out_dir="$OUT_BASE/$abi"
  mkdir -p "$out_dir"
  CGO_ENABLED=1 GOOS=android GOARCH="$goarch" CC="$cc" \
    go build -trimpath -ldflags="-s -w" -buildmode=c-shared \
    -o "$out_dir/libpebbletunnel.so" "$ROOT/cmd/libpebbletunnel"
}

build_abi "arm64-v8a" "arm64" "$TOOLCHAIN/aarch64-linux-android${API_LEVEL}-clang"
build_abi "x86_64" "amd64" "$TOOLCHAIN/x86_64-linux-android${API_LEVEL}-clang"
echo "Built Android tunnel libraries under $OUT_BASE"
