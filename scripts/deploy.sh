#!/usr/bin/env bash
# Build Delegora's production images, push them to Docker Hub, then pull and
# start the self-hosted stack on a server over SSH.
#
# Usage:
#   make deploy ENV=<server-ip>                    build and deploy every image
#   make deploy ENV=<server-ip> SERVICES="backend" build and deploy only the named services
#   scripts/deploy.sh <server-ip> [service...]
#
# Services are backend, web, collab, landing, fde-landing, docs and platform. With
# service names, only those images are built, pushed, pulled and started; the
# other services keep running their current image.
#
# Environment:
#   DEPLOY_NS    Docker Hub namespace for the images (default: tupk)
#   DEPLOY_DIR   directory on the server holding docker-compose.selfhost.yml,
#                deploy/nginx and .env (default: delegora, relative to the SSH user's home)
#   DEPLOY_USER  SSH user (default: the ssh config or the local user)
#   DEPLOY_TAG   image tag (default: 1.0.0-<ddmmyy>-<hhmmss>, the build time)
#
# The server's .env must exist before the first deploy. It holds the server's own
# secrets and URLs, so this script never copies the local .env. It is checked
# with scripts/deploy-preflight.sh before any image is built or pushed. The image
# names and tag are passed to compose as shell variables, which override .env.
set -euo pipefail

HOST="${1:?usage: scripts/deploy.sh <server-ip> [service...]}"
shift
SERVICES=("$@")

ALL_SERVICES="backend web collab landing fde-landing docs platform"
for name in "${SERVICES[@]+"${SERVICES[@]}"}"; do
  case " $ALL_SERVICES " in
    *" $name "*) ;;
    *) echo "unknown service: $name (use one of: $ALL_SERVICES)" >&2; exit 2 ;;
  esac
done

# The compose service names for the selected services. The web image runs as
# the frontend service. Empty means every service.
COMPOSE_SERVICES=""
for name in "${SERVICES[@]+"${SERVICES[@]}"}"; do
  case "$name" in
    web) COMPOSE_SERVICES="$COMPOSE_SERVICES frontend" ;;
    *) COMPOSE_SERVICES="$COMPOSE_SERVICES $name" ;;
  esac
done
COMPOSE_SERVICES="${COMPOSE_SERVICES# }"

ROOT="$(git rev-parse --show-toplevel)"
cd "$ROOT"

NS="${DEPLOY_NS:-tupk}"
REMOTE_DIR="${DEPLOY_DIR:-delegora}"
TARGET="${DEPLOY_USER:+$DEPLOY_USER@}$HOST"
TAG="${DEPLOY_TAG:-1.0.0-$(date +%d%m%y-%H%M%S)}"

echo "==> Checking SSH access and server architecture: $TARGET"
ARCH="$(ssh "$TARGET" uname -m)" || { echo "Cannot reach $TARGET over SSH." >&2; exit 1; }
case "$ARCH" in
  x86_64 | amd64) PLATFORM=linux/amd64 ;;
  aarch64 | arm64) PLATFORM=linux/arm64 ;;
  *) echo "Unsupported server architecture: $ARCH" >&2; exit 1 ;;
esac
if ! ssh "$TARGET" "test -f $REMOTE_DIR/.env"; then
  echo "$REMOTE_DIR/.env does not exist on $TARGET. Create it there first (see SELF_HOSTING.md), then run deploy again." >&2
  exit 1
fi

echo "==> Checking the production config in $TARGET:$REMOTE_DIR/.env"
ssh "$TARGET" "cat $REMOTE_DIR/.env" | bash scripts/deploy-preflight.sh -

echo "==> Building and pushing $NS/delegora-*:$TAG for $PLATFORM${SERVICES[*]:+ (${SERVICES[*]})}"
TAG="$TAG" bash scripts/build-images.sh push "$NS" "$PLATFORM" "${SERVICES[@]+"${SERVICES[@]}"}"

echo "==> Copying docker-compose.selfhost.yml and deploy/nginx to $TARGET:$REMOTE_DIR"
ssh "$TARGET" "mkdir -p $REMOTE_DIR"
ssh "$TARGET" "mkdir -p $REMOTE_DIR/deploy"
scp -q docker-compose.selfhost.yml "$TARGET:$REMOTE_DIR/"
scp -r deploy/nginx "$TARGET:$REMOTE_DIR/deploy/"

echo "==> Pulling and starting ${COMPOSE_SERVICES:-the stack} on $TARGET"
ssh "$TARGET" bash -s <<EOF
set -euo pipefail
cd "$REMOTE_DIR"
export DELEGORA_IMAGE_TAG="$TAG"
export DELEGORA_BACKEND_IMAGE="$NS/delegora-backend"
export DELEGORA_WEB_IMAGE="$NS/delegora-web"
export DELEGORA_COLLAB_IMAGE="$NS/delegora-collab"
export DELEGORA_LANDING_IMAGE="$NS/delegora-landing"
export DELEGORA_FDE_LANDING_IMAGE="$NS/delegora-fde-landing"
export DELEGORA_DOCS_IMAGE="$NS/delegora-docs"
export DELEGORA_PLATFORM_IMAGE="$NS/delegora-platform"
COMPOSE="docker compose -f docker-compose.selfhost.yml --env-file .env"
\$COMPOSE pull $COMPOSE_SERVICES
\$COMPOSE up -d --no-deps $COMPOSE_SERVICES
\$COMPOSE ps
EOF

echo "==> Deployed $NS/*:$TAG to $TARGET${COMPOSE_SERVICES:+ ($COMPOSE_SERVICES)}"
