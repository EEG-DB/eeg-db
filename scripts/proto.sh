#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

readonly BUF_PACKAGE="github.com/bufbuild/buf/cmd/buf@v1.72.0"
readonly COMMAND="${1:-lint}"

case "${COMMAND}" in
  lint)
    go run "${BUF_PACKAGE}" lint
    ;;
  generate)
    go run "${BUF_PACKAGE}" lint
    go run "${BUF_PACKAGE}" generate
    ;;
  *)
    echo "usage: scripts/proto.sh [lint|generate]" >&2
    exit 2
    ;;
esac
