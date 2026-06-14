#!/usr/bin/env bash
# EEGDB — build, package, and run helper.
#
# Usage:
#   ./scripts/eegdb.sh build      # runs swag init, then go build
#   ./scripts/eegdb.sh swagger    # only regenerate docs/
#   ./scripts/eegdb.sh package
#   ./scripts/eegdb.sh run server       # HTTP :8080 + TCP :8081
#   ./scripts/eegdb.sh run http         # HTTP only
#   ./scripts/eegdb.sh run tcp          # TCP only
#   ./scripts/eegdb.sh run import --edf /path/to/file.edf
#   ./scripts/eegdb.sh run query --study my_study --channel "EEG F3-C3"
#   ./scripts/eegdb.sh test
#   ./scripts/eegdb.sh clean
#
# Environment (optional):
#   EEGDB_CONFIG     YAML config file (optional, passed as -config)
#   EEGDB_DATA_DIR   data directory (default: <repo>/data)
#   EEGDB_PORT       HTTP port (default: 8080)
#   EEGDB_TCP_PORT   TCP port (default: 8081)
#   GOROOT / GOPATH  Go toolchain (auto-detected under $HOME/go if present)

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

BINARY_NAME="eegdb"
BUILD_DIR="${BUILD_DIR:-$ROOT/bin}"
DIST_DIR="${DIST_DIR:-$ROOT/dist}"
CONFIG_FILE="${EEGDB_CONFIG:-}"
DATA_DIR="${EEGDB_DATA_DIR:-$ROOT/data}"
HTTP_PORT="${EEGDB_PORT:-8080}"
TCP_PORT="${EEGDB_TCP_PORT:-8081}"
FLUSH_INTERVAL="${EEGDB_FLUSH_INTERVAL:-5m}"

MAIN_PKG="./cmd/eegdb"
BINARY="$BUILD_DIR/$BINARY_NAME"

# --- Go environment -----------------------------------------------------------

setup_go() {
  if command -v go >/dev/null 2>&1; then
    return 0
  fi
  if [[ -x "${GOROOT:-$HOME/go}/bin/go" ]]; then
    export GOROOT="${GOROOT:-$HOME/go}"
    export GOPATH="${GOPATH:-$HOME/gopath}"
    export PATH="$GOROOT/bin:${GOPATH}/bin:$PATH"
    return 0
  fi
  echo "error: go not found. Install Go 1.23+ or set GOROOT/PATH." >&2
  exit 1
}

version_string() {
  if git -C "$ROOT" describe --tags --always --dirty 2>/dev/null | grep -q .; then
    git -C "$ROOT" describe --tags --always --dirty
  else
    echo "dev"
  fi
}

ldflags() {
  echo "-s -w"
}

# --- Commands -----------------------------------------------------------------

SWAG_PKG="github.com/swaggo/swag/cmd/swag@v1.16.6"

cmd_swagger() {
  setup_go
  echo ">> swag init (docs/)"
  go run "$SWAG_PKG" init -g cmd/eegdb/main.go -o docs --parseDependency --parseInternal
}

cmd_build() {
  chmod +x scripts/setup-wavpack-vendor.sh
  ./scripts/setup-wavpack-vendor.sh
  cmd_swagger
  setup_go
  mkdir -p "$BUILD_DIR"
  echo ">> building $BINARY ($MAIN_PKG)"
  go build -trimpath -ldflags "$(ldflags)" -o "$BINARY" "$MAIN_PKG"
  echo ">> ok: $BINARY"
}

cmd_package() {
  cmd_build
  setup_go

  local ver os arch name archive
  ver="$(version_string)"
  os="$(go env GOOS)"
  arch="$(go env GOARCH)"
  name="eegdb-${ver}-${os}-${arch}"
  mkdir -p "$DIST_DIR/$name"

  cp "$BINARY" "$DIST_DIR/$name/"
  cp README.md API.md "$DIST_DIR/$name/" 2>/dev/null || true
  cat >"$DIST_DIR/$name/run-server.sh" <<'EOF'
#!/usr/bin/env bash
DIR="$(cd "$(dirname "$0")" && pwd)"
exec "$DIR/eegdb" -server -server-tcp \
  -data "${EEGDB_DATA_DIR:-./data}" \
  -port "${EEGDB_PORT:-8080}" \
  -tcp-port "${EEGDB_TCP_PORT:-8081}"
EOF
  chmod +x "$DIST_DIR/$name/run-server.sh"

  archive="$DIST_DIR/${name}.tar.gz"
  tar -czf "$archive" -C "$DIST_DIR" "$name"
  echo ">> package: $archive"
  ls -lh "$archive"
}

cmd_run() {
  local mode="${1:-server}"
  shift || true

  if [[ ! -x "$BINARY" ]]; then
    cmd_build
  fi
  mkdir -p "$DATA_DIR"

  case "$mode" in
    server|both)
      echo ">> HTTP+TCP server http://localhost:${HTTP_PORT} tcp=${TCP_PORT}  data=${DATA_DIR}"
      if [[ -n "$CONFIG_FILE" ]]; then
        exec "$BINARY" -config "$CONFIG_FILE" -server -server-tcp -data "$DATA_DIR" -port "$HTTP_PORT" -tcp-port "$TCP_PORT" -flush-interval "$FLUSH_INTERVAL" "$@"
      else
        exec "$BINARY" -server -server-tcp -data "$DATA_DIR" -port "$HTTP_PORT" -tcp-port "$TCP_PORT" -flush-interval "$FLUSH_INTERVAL" "$@"
      fi
      ;;
    http)
      echo ">> HTTP server http://localhost:${HTTP_PORT}  data=${DATA_DIR}"
      if [[ -n "$CONFIG_FILE" ]]; then
        exec "$BINARY" -config "$CONFIG_FILE" -server -data "$DATA_DIR" -port "$HTTP_PORT" -flush-interval "$FLUSH_INTERVAL" "$@"
      else
        exec "$BINARY" -server -data "$DATA_DIR" -port "$HTTP_PORT" -flush-interval "$FLUSH_INTERVAL" "$@"
      fi
      ;;
    tcp)
      echo ">> TCP server port=${TCP_PORT}  data=${DATA_DIR}"
      if [[ -n "$CONFIG_FILE" ]]; then
        exec "$BINARY" -config "$CONFIG_FILE" -server-tcp -data "$DATA_DIR" -tcp-port "$TCP_PORT" -flush-interval "$FLUSH_INTERVAL" "$@"
      else
        exec "$BINARY" -server-tcp -data "$DATA_DIR" -tcp-port "$TCP_PORT" -flush-interval "$FLUSH_INTERVAL" "$@"
      fi
      ;;
    import)
      local edf=""
      while [[ $# -gt 0 ]]; do
        case "$1" in
          --edf) edf="$2"; shift 2 ;;
          --study) echo "warning: --study is ignored for import; ID is assigned by the server" >&2; shift 2 ;;
          *) echo "unknown arg: $1" >&2; exit 1 ;;
        esac
      done
      if [[ -z "$edf" ]]; then
        echo "usage: $0 run import --edf FILE.edf" >&2
        exit 1
      fi
      exec "$BINARY" -data "$DATA_DIR" -import-edf "$edf" "$@"
      ;;
    query)
      local study="" channel=""
      while [[ $# -gt 0 ]]; do
        case "$1" in
          --study) study="$2"; shift 2 ;;
          --channel) channel="$2"; shift 2 ;;
          *) echo "unknown arg: $1" >&2; exit 1 ;;
        esac
      done
      if [[ -z "$study" || -z "$channel" ]]; then
        echo "usage: $0 run query --study STUDY_ID --channel CHANNEL_LABEL" >&2
        exit 1
      fi
      exec "$BINARY" -data "$DATA_DIR" -query -study "$study" -channel "$channel" "$@"
      ;;
    *)
      echo "unknown run mode: $mode (server|both|http|tcp|import|query)" >&2
      exit 1
      ;;
  esac
}

cmd_test() {
  setup_go
  echo ">> generate test fixtures (testdata/)"
  CGO_ENABLED=1 go run ./cmd/gentestfixtures
  echo ">> go test ./..."
  CGO_ENABLED=1 go test ./... -count=1 "$@"
}

cmd_clean() {
  rm -rf "$BUILD_DIR" "$DIST_DIR"
  echo ">> removed $BUILD_DIR and $DIST_DIR"
}

usage() {
  cat <<EOF
EEGDB build / package / run script

Usage:
  $0 swagger            Regenerate docs/ (swag init)
  $0 build              Swagger + compile to $BINARY
  $0 package            Build + dist tarball under $DIST_DIR/
  $0 run server         Start HTTP (:8080) + TCP (:8081)
  $0 run both           Same as run server
  $0 run http           HTTP API only
  $0 run tcp            TCP binary server only
  $0 run import --edf F
  $0 run query --study ID --channel LABEL
  $0 test [go test args...]
  $0 clean              Remove bin/ and dist/

Examples:
  $0 build
  $0 run server
  EEGDB_PORT=9000 $0 run server
  $0 run import --edf /data/rec.edf
  $0 package

Repo: $ROOT
EOF
}

main() {
  local cmd="${1:-help}"
  shift || true
  case "$cmd" in
    swagger) cmd_swagger "$@" ;;
    build) cmd_build "$@" ;;
    package|pack) cmd_package "$@" ;;
    run) cmd_run "$@" ;;
    test) cmd_test "$@" ;;
    clean) cmd_clean "$@" ;;
    help|-h|--help) usage ;;
    *)
      echo "unknown command: $cmd" >&2
      usage
      exit 1
      ;;
  esac
}

main "$@"
