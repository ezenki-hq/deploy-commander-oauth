#!/bin/sh
set -eu

SCRIPT_DIR=$(CDPATH= cd "$(dirname "$0")" && pwd)
docker build --tag ezenki/deploy-commander-oauth:latest "$SCRIPT_DIR"
