#!/bin/sh
# Build the Spixr web frontend and sync it into internal/web/assets.
# Requires a global TypeScript compiler (tsc); no external JS libraries are used.
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"

if ! command -v tsc >/dev/null 2>&1; then
    echo "build-web: tsc not found in PATH (TypeScript 6.x is required)" >&2
    exit 1
fi

rm -rf web/dist
mkdir -p web/dist

tsc -p web/tsconfig.json

cp web/index.html web/dist/index.html
cp web/src/style.css web/dist/style.css

# Replace the embedded assets with the freshly built frontend.
rm -rf internal/web/assets
mkdir -p internal/web/assets
cp -R web/dist/. internal/web/assets/

echo "build-web: built web/dist and synced internal/web/assets"
