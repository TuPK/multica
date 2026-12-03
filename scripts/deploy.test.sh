#!/usr/bin/env bash
# Checks that the deploy and image build scripts reject unknown service names
# before they reach ssh, docker or the network.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
STUBS="$(mktemp -d)"
trap 'rm -rf "$STUBS"' EXIT

# Any call to ssh or docker means the validation did not stop the script.
for tool in ssh docker scp; do
  printf '#!/usr/bin/env bash\necho "%s must not run" >&2\nexit 99\n' "$tool" > "$STUBS/$tool"
  chmod +x "$STUBS/$tool"
done

fail() { echo "FAIL: $*" >&2; exit 1; }

set +e
out="$(cd "$ROOT" && PATH="$STUBS:$PATH" bash scripts/deploy.sh 127.0.0.1 backend nope 2>&1)"
code=$?
set -e
[ "$code" -eq 2 ] || fail "deploy.sh with an unknown service exited $code, want 2 ($out)"
case "$out" in *"unknown service: nope"*) ;; *) fail "deploy.sh did not name the unknown service: $out" ;; esac

set +e
out="$(cd "$ROOT" && PATH="$STUBS:$PATH" bash scripts/build-images.sh push tupk linux/amd64 web nope 2>&1)"
code=$?
set -e
[ "$code" -eq 2 ] || fail "build-images.sh with an unknown service exited $code, want 2 ($out)"
case "$out" in *"unknown service: nope"*) ;; *) fail "build-images.sh did not name the unknown service: $out" ;; esac

echo "ok: unknown service names are rejected before ssh or docker runs"

# With a service name only that image is built; with none, every image is built.
mkdir -p "$STUBS/fake"
printf '#!/usr/bin/env bash\nexit 0\n' > "$STUBS/fake/docker"
chmod +x "$STUBS/fake/docker"
built="$(cd "$ROOT" && PATH="$STUBS/fake:$PATH" TAG=t bash scripts/build-images.sh push ns linux/amd64 web 2>/dev/null | grep '^built' || true)"
[ "$built" = "built ns/delegora-web:t" ] || fail "web-only build printed: $built"
count="$(cd "$ROOT" && PATH="$STUBS/fake:$PATH" TAG=t bash scripts/build-images.sh push ns linux/amd64 2>/dev/null | grep -c '^built' || true)"
[ "$count" -eq 7 ] || fail "full build produced $count images, want 7"

echo "ok: a named service builds only its image; no name builds all seven"
