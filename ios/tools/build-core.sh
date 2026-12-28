#!/usr/bin/env bash
# Builds afv as a static library: build/core/iphoneos for iPhones, build/core/iphonesimulator with the made-up
# vaults of demo_ios.go for the tests. Needs Xcode and Go.
set -euo pipefail
cd "$(dirname "$0")/../.."
build() { # SDK TARGET TAGS
  local out=ios/build/core/$1
  mkdir -p "$out"
  CGO_ENABLED=1 GOOS=ios GOARCH=arm64 \
    CC="$(xcrun --sdk "$1" --find clang) -isysroot $(xcrun --sdk "$1" --show-sdk-path) -target $2" \
    go build -trimpath -buildvcs=false -buildmode=c-archive -tags="$3" -ldflags="-s -w" -o "$out/libafv.a" .
}
build iphoneos arm64-apple-ios16.0 ""
build iphonesimulator arm64-apple-ios16.0-simulator afvdemo
