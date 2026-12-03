#!/usr/bin/env sh
# Build ReqBox: frontend (Vite) -> embedded into a single Go binary.
#
#   ./build.sh                 build for this machine (works inside Termux)
#   ./build.sh android-arm64   cross-compile for Android/Termux (arm64)
#   ./build.sh linux-arm64     static linux/arm64 binary (also runs on Termux)
#   ./build.sh all             all release targets into ./dist
#   SKIP_WEB=1 ./build.sh ...  reuse the existing frontend build
set -eu

cd "$(dirname "$0")"
VERSION="${VERSION:-$(git describe --tags --exact-match 2>/dev/null || echo "0.1.0-$(git rev-parse --short HEAD 2>/dev/null || echo dev)")}"
LDFLAGS="-s -w -X github.com/matrachma/reqbox/internal/server.Version=${VERSION#v}"

build_web() {
  if [ "${SKIP_WEB:-0}" = "1" ] && [ -f internal/webui/dist/index.html ]; then
    echo "==> Skipping frontend build (SKIP_WEB=1)"
    return
  fi
  if ! command -v npm >/dev/null 2>&1; then
    echo "error: npm not found. In Termux: pkg install nodejs-lts" >&2
    exit 1
  fi
  echo "==> Building frontend"
  (cd web && { [ -d node_modules ] || npm ci --no-audit --no-fund; } && npm run build)
}

go_build() { # GOOS GOARCH OUTPUT
  echo "==> Building $3 ($1/$2)"
  CGO_ENABLED=0 GOOS="$1" GOARCH="$2" go build -trimpath -ldflags "$LDFLAGS" -o "$3" ./cmd/reqbox
}

target="${1:-native}"
build_web
case "$target" in
  native)        CGO_ENABLED=0 go build -trimpath -ldflags "$LDFLAGS" -o reqbox ./cmd/reqbox && echo "==> Built ./reqbox" ;;
  android-arm64) go_build android arm64 dist/reqbox-android-arm64 ;;
  linux-arm64)   go_build linux arm64 dist/reqbox-linux-arm64 ;;
  linux-amd64)   go_build linux amd64 dist/reqbox-linux-amd64 ;;
  all)
    go_build android arm64 dist/reqbox-android-arm64
    go_build linux arm64 dist/reqbox-linux-arm64
    go_build linux amd64 dist/reqbox-linux-amd64
    go_build darwin arm64 dist/reqbox-darwin-arm64
    go_build windows amd64 dist/reqbox-windows-amd64.exe
    ;;
  *) echo "unknown target: $target" >&2; exit 2 ;;
esac
