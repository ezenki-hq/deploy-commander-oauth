#!/bin/sh
set -eu

SCRIPT_DIR=$(CDPATH= cd "$(dirname "$0")" && pwd)
SERVER_IMAGE=ezenki/deploy-commander-oauth:latest
RECURRING_IMAGE=ezenki/deploy-commander-oauth-recurring:latest
PLATFORMS=linux/amd64,linux/arm64
SERVER_ARCHIVE="$SCRIPT_DIR/deploy-commander-oauth.oci.tar"
RECURRING_ARCHIVE="$SCRIPT_DIR/deploy-commander-oauth-recurring.oci.tar"

case ${1-} in
  "")
    MODE=push
    ;;
  --push)
    MODE=push
    ;;
  --archive)
    MODE=archive
    ;;
  *)
    printf 'Usage: %s [--push|--archive]\n' "$0" >&2
    exit 2
    ;;
esac

if [ "$#" -gt 1 ]; then
  printf 'Usage: %s [--push|--archive]\n' "$0" >&2
  exit 2
fi

if [ -n "${BUILDX_BUILDER:-}" ]; then
  BUILDER=$BUILDX_BUILDER
else
  BUILDER=oauth-manager-multiplatform
  if ! docker buildx inspect "$BUILDER" >/dev/null 2>&1; then
    docker buildx create --name "$BUILDER" --driver docker-container
  fi
fi

build_image() {
  TARGET=$1
  IMAGE=$2
  ARCHIVE=$3
  if [ "$MODE" = push ]; then
    docker buildx build --builder "$BUILDER" --target "$TARGET" --platform "$PLATFORMS" --tag "$IMAGE" --push "$SCRIPT_DIR"
  else
    docker buildx build --builder "$BUILDER" --target "$TARGET" --platform "$PLATFORMS" --tag "$IMAGE" --output "type=oci,dest=$ARCHIVE" "$SCRIPT_DIR"
  fi
}

if [ "$MODE" = push ]; then
  build_image recurring "$RECURRING_IMAGE" "$RECURRING_ARCHIVE"
  build_image server "$SERVER_IMAGE" "$SERVER_ARCHIVE"
else
  build_image server "$SERVER_IMAGE" "$SERVER_ARCHIVE"
  build_image recurring "$RECURRING_IMAGE" "$RECURRING_ARCHIVE"
fi
