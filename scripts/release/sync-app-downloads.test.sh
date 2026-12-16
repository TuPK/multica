#!/usr/bin/env bash
# Tests for sync-app-downloads.sh, using a local directory as the release source.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
script="$here/sync-app-downloads.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

failures=0
pass() { echo "ok   $1"; }
fail() { echo "FAIL $1"; failures=$((failures + 1)); }

packages=(
  "delegora-connect-1.261216.70-x64.exe"
  "delegora-connect-1.261216.70-x64.AppImage"
)
manifests=(latest.yml latest-arm64.yml latest-mac.yml latest-x64-mac.yml latest-linux.yml latest-linux-arm64.yml release.json)

# make_source <dir>: a complete release with a SHA256SUMS covering every file.
make_source() {
  local dir="$1" f
  mkdir -p "$dir"
  for f in "${packages[@]}" "${manifests[@]}"; do
    echo "content of $f" > "$dir/$f"
  done
  (cd "$dir" && sha256sum "${packages[@]}" "${manifests[@]}" > SHA256SUMS)
}

# 1. A complete release is published, and the target holds exactly its files.
src="$work/ok-src"; dst="$work/ok-dst"
make_source "$src"
if out="$(bash "$script" "$src" "$dst" 2>&1)"; then
  missing=""
  for f in "${packages[@]}" "${manifests[@]}" SHA256SUMS; do
    [ -f "$dst/$f" ] || missing="$missing $f"
    cmp -s "$src/$f" "$dst/$f" 2>/dev/null || missing="$missing $f(content)"
  done
  if [ -z "$missing" ]; then pass "publishes a complete release"; else fail "publishes a complete release (missing:$missing)"; fi
else
  fail "publishes a complete release: $out"
fi

# 2. Packages are published before the manifests, and SHA256SUMS last.
last_package_line=0; first_manifest_line=0; line=0
while IFS= read -r l; do
  line=$((line + 1))
  case "$l" in
    "published ${packages[1]}") last_package_line=$line ;;
    "published latest.yml") [ "$first_manifest_line" -eq 0 ] && first_manifest_line=$line ;;
  esac
done <<< "$out"
last_line="$(printf '%s\n' "$out" | tail -1)"
if [ "$last_package_line" -gt 0 ] && [ "$first_manifest_line" -gt "$last_package_line" ] && [ "$last_line" = "published SHA256SUMS" ]; then
  pass "packages first, manifests and SHA256SUMS last"
else
  fail "publish order (packages $last_package_line, manifest $first_manifest_line, last '$last_line')"
fi

# 3. A checksum mismatch publishes nothing and keeps the previous files.
src="$work/bad-src"; dst="$work/bad-dst"
make_source "$src"
mkdir -p "$dst"
echo "previous release" > "$dst/latest.yml"
echo "tampered" > "$src/${packages[0]}"
if bash "$script" "$src" "$dst" >/dev/null 2>&1; then
  fail "rejects a checksum mismatch"
elif [ "$(cat "$dst/latest.yml")" = "previous release" ] && [ ! -e "$dst/${packages[0]}" ]; then
  pass "rejects a checksum mismatch and keeps the previous files"
else
  fail "rejects a checksum mismatch and keeps the previous files"
fi

# 4. A platform whose manifest is missing publishes nothing.
src="$work/nomanifest-src"; dst="$work/nomanifest-dst"
make_source "$src"
rm "$src/latest-linux-arm64.yml"
(cd "$src" && sha256sum "${packages[@]}" latest.yml latest-arm64.yml latest-mac.yml latest-x64-mac.yml latest-linux.yml release.json > SHA256SUMS)
if bash "$script" "$src" "$dst" >/dev/null 2>&1; then
  fail "rejects a release missing a platform manifest"
elif [ ! -e "$dst/${packages[0]}" ]; then
  pass "rejects a release missing a platform manifest"
else
  fail "rejects a release missing a platform manifest"
fi

# 5. A package listed in SHA256SUMS but absent publishes nothing.
src="$work/nopkg-src"; dst="$work/nopkg-dst"
make_source "$src"
rm "$src/${packages[1]}"
if bash "$script" "$src" "$dst" >/dev/null 2>&1; then
  fail "rejects a release with a missing package"
elif [ ! -e "$dst/${packages[0]}" ] && [ ! -e "$dst/latest.yml" ]; then
  pass "rejects a release with a missing package"
else
  fail "rejects a release with a missing package"
fi

if [ "$failures" -gt 0 ]; then
  echo "$failures failing case(s)"
  exit 1
fi
echo "all sync-app-downloads cases pass"
