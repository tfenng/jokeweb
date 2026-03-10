#!/usr/bin/env bash

set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
OUT_DIR="$ROOT_DIR/dist"
APP_NAME="jokeweb"

mkdir -p "$OUT_DIR"

echo "Building $APP_NAME ..."

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -o "$OUT_DIR/$APP_NAME" .

cp "$ROOT_DIR/config.yaml" "$OUT_DIR/config.yaml"

echo "Built: $OUT_DIR/$APP_NAME"
