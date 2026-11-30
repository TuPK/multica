#!/usr/bin/env bash
# Build the custom images of the self-hosted stack from this checkout. These are
# the services docker-compose.selfhost.yml runs from source; the upstream images
# (postgres, redis, seaweedfs, WeKnora) are pulled, not built.
#
# Usage:
#   scripts/build-images.sh local
#       Build for this machine and tag them delegora-<name>:local.
#   scripts/build-images.sh push <namespace> <platform>
#       Build for <platform> and push them as <namespace>/delegora-<name>:<TAG>.
#
# Environment:
#   TAG  tag for push mode (default: 1.0.0-<ddmmyy>-<hhmmss>, the build time)
set -euo pipefail

MODE="${1:?usage: scripts/build-images.sh local | push <namespace> <platform>}"
ROOT="$(git rev-parse --show-toplevel)"
cd "$ROOT"

COMMIT="$(git rev-parse --short HEAD)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

case "$MODE" in
  local)
    PREFIX="delegora-"
    TAG="local"
    OUTPUT=(--load)
    ;;
  push)
    NS="${2:?usage: scripts/build-images.sh push <namespace> <platform>}"
    PLATFORM="${3:?usage: scripts/build-images.sh push <namespace> <platform>}"
    PREFIX="$NS/delegora-"
    TAG="${TAG:-1.0.0-$(date +%d%m%y-%H%M%S)}"
    OUTPUT=(--platform "$PLATFORM" --push)
    ;;
  *)
    echo "unknown mode: $MODE (use local or push)" >&2
    exit 2
    ;;
esac

# Builds can fail on transient network resets while fetching modules or base
# images, so each image gets up to three attempts.
build() {
  local name="$1" dockerfile="$2" attempt
  shift 2
  for attempt in 1 2 3; do
    if docker buildx build "${OUTPUT[@]}" --network=host \
      -f "$dockerfile" -t "$PREFIX$name:$TAG" "$@" .; then
      echo "built $PREFIX$name:$TAG"
      return 0
    fi
    echo "Build of $name failed (attempt $attempt of 3)" >&2
  done
  echo "Giving up on $name" >&2
  return 1
}

build backend Dockerfile \
  --build-arg VERSION="$TAG" --build-arg COMMIT="$COMMIT" --build-arg DATE="$BUILD_DATE"
build web Dockerfile.web --build-arg NEXT_PUBLIC_APP_VERSION="$TAG"
build collab Dockerfile.collab
build landing Dockerfile.landing \
  --build-arg PUBLIC_APP_URL="${PUBLIC_APP_URL:-https://app.delegora.io.vn}" \
  --build-arg PUBLIC_PLATFORM_URL="${PUBLIC_PLATFORM_URL:-https://platform.delegora.io.vn}"
build platform platform-management/Dockerfile
