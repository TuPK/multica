#!/usr/bin/env bash
# Build Delegora's production images, push them to Docker Hub, then pull and
# start the full self-hosted stack on a server over SSH.
#
# Usage:
#   make deploy ENV=<server-ip>
#   scripts/deploy.sh <server-ip>
#
# Environment:
#   DEPLOY_NS    Docker Hub namespace for the images (default: tupk)
#   DEPLOY_DIR   directory on the server holding docker-compose.selfhost.yml and
#                .env (default: delegora, relative to the SSH user's home)
#   DEPLOY_USER  SSH user (default: the ssh config or the local user)
#   DEPLOY_TAG   image tag (default: git describe, e.g. 32fd0e4 or 32fd0e4-dirty)
#
# The server's .env must exist before the first deploy. It holds the server's own
# secrets and URLs, so this script never copies the local .env. The image names
# and tag are passed to compose as shell variables, which override .env.
set -euo pipefail

HOST="${1:?usage: scripts/deploy.sh <server-ip>}"
ROOT="$(git rev-parse --show-toplevel)"
cd "$ROOT"

NS="${DEPLOY_NS:-tupk}"
REMOTE_DIR="${DEPLOY_DIR:-delegora}"
TARGET="${DEPLOY_USER:+$DEPLOY_USER@}$HOST"
TAG="${DEPLOY_TAG:-$(git describe --always --dirty --abbrev=7)}"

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

echo "==> Building and pushing $NS/multica-*:$TAG for $PLATFORM"
TAG="$TAG" bash scripts/build-images.sh push "$NS" "$PLATFORM"

echo "==> Copying docker-compose.selfhost.yml to $TARGET:$REMOTE_DIR"
ssh "$TARGET" "mkdir -p $REMOTE_DIR"
scp -q docker-compose.selfhost.yml "$TARGET:$REMOTE_DIR/"

echo "==> Pulling and starting the stack on $TARGET"
ssh "$TARGET" bash -s <<EOF
set -euo pipefail
cd "$REMOTE_DIR"
export MULTICA_IMAGE_TAG="$TAG"
export MULTICA_BACKEND_IMAGE="$NS/multica-backend"
export MULTICA_WEB_IMAGE="$NS/multica-web"
export MULTICA_COLLAB_IMAGE="$NS/multica-collab"
export MULTICA_LANDING_IMAGE="$NS/multica-landing"
export MULTICA_PLATFORM_IMAGE="$NS/multica-platform"
export KNOWLEDGE_IMAGE_NAMESPACE="$NS"
COMPOSE="docker compose -f docker-compose.selfhost.yml --env-file .env"
\$COMPOSE pull
\$COMPOSE up -d
\$COMPOSE ps
EOF

echo "==> Deployed $NS/*:$TAG to $TARGET"
