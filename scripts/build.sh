#!/usr/bin/env bash
set -euo pipefail
project_root=$(cd "$(dirname "$0")/.." && pwd)
output=${1:-"$project_root/backend/server"}
case "$output" in /*) ;; *) output="$PWD/$output" ;; esac
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT

cd "$project_root/frontend"
npm ci --no-fund --no-audit
npm run build

# Compile a fresh embed tree without altering the checkout or shipping stale bundles.
cd "$project_root/backend"
tar --exclude=cmd/server/webdist -cf - go.mod go.sum cmd internal migrations | tar -xf - -C "$stage"
mkdir -p "$stage/cmd/server/webdist"
cp -R "$project_root/frontend/dist/." "$stage/cmd/server/webdist/"
cd "$stage"
GOWORK=off go build -mod=readonly -o "$output" ./cmd/server
