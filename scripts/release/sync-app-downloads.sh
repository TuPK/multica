#!/usr/bin/env bash
# Publish a Delegora Connect release into the directory the landing server serves at /downloads/app/.
#
# Usage: scripts/release/sync-app-downloads.sh <source-dir> <target-dir>
#
# source-dir holds the installers, the update manifests, release.json and SHA256SUMS
# (written by apps/connect/scripts/package.mjs). Nothing is written to target-dir unless
# every file listed in SHA256SUMS matches its checksum and every manifest is present and
# listed. Installers are copied first and the manifests last, so a client never reads a
# manifest that names a file not yet in place. Earlier installers stay in place.
set -euo pipefail

# Files the clients read. electron-updater reads the latest*.yml feeds for each platform
# and architecture; the web app reads release.json.
MANIFESTS=(latest.yml latest-arm64.yml latest-mac.yml latest-x64-mac.yml latest-linux.yml latest-linux-arm64.yml release.json)

if [ "$#" -ne 2 ]; then
  echo "usage: $0 <source-dir> <target-dir>" >&2
  exit 2
fi
src="$1"
dst="$2"

fail() {
  echo "sync-app-downloads: $*" >&2
  exit 1
}

[ -f "$src/SHA256SUMS" ] || fail "no SHA256SUMS in $src"

# Every manifest must be present and covered by the checksum list.
for m in "${MANIFESTS[@]}"; do
  [ -f "$src/$m" ] || fail "missing manifest $m"
  awk -v name="$m" '{ n = $2; sub(/^\*/, "", n); if (n == name) found = 1 } END { exit !found }' "$src/SHA256SUMS" \
    || fail "$m is not listed in SHA256SUMS"
done

# Every listed file must exist and match. A failure here stops before anything is copied.
(cd "$src" && sha256sum --check --quiet SHA256SUMS) || fail "checksum check failed in $src"

is_manifest() {
  local name="$1" m
  for m in "${MANIFESTS[@]}"; do
    [ "$m" = "$name" ] && return 0
  done
  return 1
}

publish() {
  local name="$1"
  cp "$src/$name" "$dst/.$name.tmp"
  mv -f "$dst/.$name.tmp" "$dst/$name"
  echo "published $name"
}

mkdir -p "$dst"

packages=()
while read -r _ name; do
  name="${name#\*}"
  is_manifest "$name" && continue
  packages+=("$name")
done < "$src/SHA256SUMS"

for name in "${packages[@]}"; do
  publish "$name"
done
for m in "${MANIFESTS[@]}"; do
  publish "$m"
done
publish SHA256SUMS
