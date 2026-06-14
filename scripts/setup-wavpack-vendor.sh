#!/usr/bin/env bash
# Fetch WavPack C headers into pkg/compress/wavpacknative/vendor/ (gitignored).
# Required for CGO build on fresh clones. Safe to re-run (no-op if present).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VENDOR="${ROOT}/pkg/compress/wavpacknative/vendor"
HEADER="${VENDOR}/include/wavpack.h"

if [[ -f "$HEADER" ]]; then
  echo ">> wavpack vendor ok: $HEADER"
  exit 0
fi

if ! command -v git >/dev/null 2>&1; then
  echo "error: git required to clone WavPack headers" >&2
  exit 1
fi

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

echo ">> cloning WavPack headers into ${VENDOR}"
git clone --depth 1 https://github.com/dbry/WavPack.git "$TMP/wavpack"
mkdir -p "${VENDOR}/include" "${VENDOR}/src"
cp "$TMP/wavpack/include/wavpack.h" "${VENDOR}/include/"
cp "$TMP/wavpack/src/"*.h "${VENDOR}/src/"
echo ">> ok: wavpack vendor ready"
