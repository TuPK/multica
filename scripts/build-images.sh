#!/usr/bin/env bash
# Build the custom images of the self-hosted stack from this checkout. These are
# the services docker-compose.selfhost.yml runs from source; the upstream images
# (postgres, redis, seaweedfs, WeKnora) are pulled, not built.
#
# Usage:
#   scripts/build-images.sh local [service...]
#       Build for this machine and tag them delegora-<name>:local.
#   scripts/build-images.sh push <namespace> <platform> [service...]
#       Build for <platform> and push them as <namespace>/delegora-<name>:<TAG>.
#
# With no service names every image is built. With service names only those are
# built; a name is one of: backend web collab landing fde-landing platform node.
#
# Environment:
#   TAG  tag for push mode (default: 1.0.0-<ddmmyy>-<hhmmss>, the build time)
set -euo pipefail

ALL_SERVICES="backend web collab landing fde-landing platform node"
MODE="${1:?usage: scripts/build-images.sh local | push <namespace> <platform> [service...]}"
ROOT="$(git rev-parse --show-toplevel)"
cd "$ROOT"

COMMIT="$(git rev-parse --short HEAD)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

case "$MODE" in
  local)
    PREFIX="delegora-"
    TAG="local"
    OUTPUT=(--load)
    shift
    ;;
  push)
    NS="${2:?usage: scripts/build-images.sh push <namespace> <platform> [service...]}"
    PLATFORM="${3:?usage: scripts/build-images.sh push <namespace> <platform> [service...]}"
    PREFIX="$NS/delegora-"
    TAG="${TAG:-1.0.0-$(date +%d%m%y-%H%M%S)}"
    OUTPUT=(--platform "$PLATFORM" --push)
    shift 3
    ;;
  *)
    echo "unknown mode: $MODE (use local or push)" >&2
    exit 2
    ;;
esac

SELECTED=("$@")
for name in "${SELECTED[@]+"${SELECTED[@]}"}"; do
  case " $ALL_SERVICES " in
    *" $name "*) ;;
    *) echo "unknown service: $name (use one of: $ALL_SERVICES)" >&2; exit 2 ;;
  esac
done

# wanted <name> is true when the service is built: all of them, or the ones named.
wanted() {
  local name="$1" s
  [ "${#SELECTED[@]}" -eq 0 ] && return 0
  for s in "${SELECTED[@]}"; do
    [ "$s" = "$name" ] && return 0
  done
  return 1
}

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

if wanted backend; then
  build backend Dockerfile \
    --build-arg VERSION="$TAG" --build-arg COMMIT="$COMMIT" --build-arg DATE="$BUILD_DATE"
fi
if wanted web; then
  build web Dockerfile.web --build-arg NEXT_PUBLIC_APP_VERSION="$TAG"
fi
if wanted collab; then
  build collab Dockerfile.collab
fi
if wanted landing; then
  build landing Dockerfile.landing \
    --build-arg PUBLIC_APP_URL="${PUBLIC_APP_URL:-https://app.delegora.io.vn}" \
    --build-arg PUBLIC_PLATFORM_URL="${PUBLIC_PLATFORM_URL:-https://platform.delegora.io.vn}" \
    --build-arg CLIENT_VERSION="$(git describe --tags --always --dirty)" \
    --build-arg CLIENT_COMMIT="$COMMIT" --build-arg CLIENT_BUILD_COMMIT="$(git rev-parse HEAD)"
fi
if wanted fde-landing; then
  build fde-landing Dockerfile.fde-landing \
    --build-arg PUBLIC_APP_URL="${PUBLIC_APP_URL:-https://app.delegora.io.vn}"
fi
if wanted platform; then
  build platform platform-management/Dockerfile
fi
if wanted node; then
  build node Dockerfile.node \
    --build-arg VERSION="$TAG" --build-arg COMMIT="$COMMIT" --build-arg DATE="$BUILD_DATE"
fi
