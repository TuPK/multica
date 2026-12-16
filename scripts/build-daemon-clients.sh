#!/usr/bin/env bash
# Build the daemon client (the `delegora` CLI, which runs `delegora daemon start`)
# for every desktop platform, and package each one as a download for the landing
# page. Output: one archive per platform plus checksums.txt.
#
# Usage:
#   scripts/build-daemon-clients.sh [output-dir]
#
# Default output: apps/landing/public/downloads (git-ignored). Dockerfile.landing
# runs this too, so the landing image ships the same files.
#
# Environment (set these when building without the .git directory, as the
# Dockerfile.landing clients stage does; otherwise they come from git):
#   CLIENT_VERSION       release version embedded in the binary and written to version.json
#                        (default: scripts/release/version.sh for HEAD, else "dev")
#   CLIENT_COMMIT        short revision (default: git rev-parse --short HEAD, else "unknown")
#   CLIENT_BUILD_COMMIT  full revision (default: git rev-parse HEAD, else "unknown")
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

OUT_DIR="${1:-$ROOT_DIR/apps/landing/public/downloads}"
VERSION="${CLIENT_VERSION:-$(bash "$ROOT_DIR/scripts/release/version.sh" 2>/dev/null || echo dev)}"
COMMIT="${CLIENT_COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo unknown)}"
BUILD_COMMIT="${CLIENT_BUILD_COMMIT:-$(git rev-parse HEAD 2>/dev/null || echo unknown)}"
DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

# The CLI embeds template data generated from catalog/ (not committed).
node scripts/catalog/cli.mjs build --target go

rm -rf "$OUT_DIR"
mkdir -p "$OUT_DIR"
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT

for target in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
  goos="${target%/*}"
  goarch="${target#*/}"
  exe="delegora"
  name="delegora-cli-${goos}-${goarch}"
  if [ "$goos" = "windows" ]; then
    exe="delegora.exe"
  fi

  mkdir -p "$stage/$name"
  (
    cd server
    CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath \
      -ldflags "-s -w -X main.version=$VERSION -X main.commit=$COMMIT -X main.buildCommit=$BUILD_COMMIT -X main.date=$DATE" \
      -o "$stage/$name/$exe" ./cmd/delegora
  )
  cp LICENSE "$stage/$name/" 2>/dev/null || true

  if [ "$goos" = "windows" ]; then
    (cd "$stage" && zip -qr "$OUT_DIR/$name.zip" "$name")
  else
    tar -C "$stage" -czf "$OUT_DIR/$name.tar.gz" "$name"
  fi
  rm -rf "$stage/$name"
  echo "built $name"
done

(
  cd "$OUT_DIR"
  sha256sum delegora-cli-* > checksums.txt
)

# version.json is the download server's manifest: the apps read the version
# from it, and the CLI and daemon use it to find the archive for their platform.
{
  printf '{"version":"%s","files":[' "$VERSION"
  sep=""
  for file in "$OUT_DIR"/delegora-cli-*; do
    name="$(basename "$file")"
    base="${name#delegora-cli-}"
    base="${base%%.*}" # linux-amd64
    sum="$(sha256sum "$file" | cut -d' ' -f1)"
    printf '%s{"name":"%s","os":"%s","arch":"%s","sha256":"%s"}' \
      "$sep" "$name" "${base%%-*}" "${base#*-}" "$sum"
    sep=","
  done
  printf ']}\n'
} > "$OUT_DIR/version.json"

echo "client version $VERSION ($COMMIT) written to $OUT_DIR"
