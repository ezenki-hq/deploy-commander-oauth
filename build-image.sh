#!/bin/sh
set -eu

SCRIPT_DIR=$(CDPATH= cd "$(dirname "$0")" && pwd)
IMAGE=ezenki/deploy-commander-oauth:latest
PLATFORMS=linux/amd64,linux/arm64
ARCHIVE="$SCRIPT_DIR/deploy-commander-oauth.oci.tar"

case ${1-} in
  "")
    OUTPUT="type=oci,dest=$ARCHIVE"
    ;;
  --push)
    OUTPUT=push
    ;;
  *)
    printf 'Usage: %s [--push]\n' "$0" >&2
    exit 2
    ;;
esac

if [ "$#" -gt 1 ]; then
  printf 'Usage: %s [--push]\n' "$0" >&2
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

if [ "$OUTPUT" = push ]; then
  docker buildx build --builder "$BUILDER" --platform "$PLATFORMS" --tag "$IMAGE" --push "$SCRIPT_DIR"
else
  docker buildx build --builder "$BUILDER" --platform "$PLATFORMS" --tag "$IMAGE" --output "$OUTPUT" "$SCRIPT_DIR"
fi
