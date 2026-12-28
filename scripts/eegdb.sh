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
#   EEGDB_CONFIG     YAML config file (default: <repo>/eegdb.yaml)
#   GOROOT / GOPATH  Go toolchain (auto-detected under $HOME/go if present)

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

BINARY_NAME="eegdb"
BUILD_DIR="${BUILD_DIR:-$ROOT/bin}"
DIST_DIR="${DIST_DIR:-$ROOT/dist}"
CONFIG_FILE="${EEGDB_CONFIG:-$ROOT/eegdb.yaml}"
PYTHON_CLIENT_DIR="${PYTHON_CLIENT_DIR:-$ROOT/../eegdb-studio}"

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

require_config() {
  if [[ ! -f "$CONFIG_FILE" ]]; then
    echo "error: config file not found: $CONFIG_FILE" >&2
    echo "hint: cp config.example.yaml eegdb.yaml" >&2
    exit 1
  fi
}

# --- Commands -----------------------------------------------------------------

SWAG_PKG="github.com/swaggo/swag/cmd/swag@v1.16.6"
SWAG_DIRS="cmd/eegdb,internal/transport/httpapi,internal/application"

cmd_swagger() {
  setup_go
  echo ">> swag init (docs/)"
  go run "$SWAG_PKG" init -g main.go -d "$SWAG_DIRS" -o docs --parseInternal --parseDependency
}

cmd_generate() {
  setup_go
  cmd_swagger
  ./proto/proto.sh generate
  go run ./tests/gentcpfixtures
}

cmd_sync_python_protocol() {
  setup_go
  ./proto/proto.sh generate
  go run ./tests/gentcpfixtures
  python3 proto/sync_python_protocol.py --client-dir "$PYTHON_CLIENT_DIR"
}

cmd_check_python_protocol() {
  python3 proto/sync_python_protocol.py \
    --client-dir "$PYTHON_CLIENT_DIR" --check
}

cmd_build() {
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
  mkdir -p "$DIST_DIR/$name/THIRD_PARTY_LICENSES"

  cp "$BINARY" "$DIST_DIR/$name/"
  cp README.md README.en.md config.example.yaml LICENSE NOTICE COMMERCIAL_LICENSE.md "$DIST_DIR/$name/"
  # Rebase the standalone API guide from docs/zh-CN/reference to the package root.
  sed -e 's|](README.md)|](docs/zh-CN/reference/README.md)|g' \
      -e 's|](\.\./\.\./\.\./|](|g' -e 's|](\.\./\.\./|](docs/|g' \
      -e 's|](\.\./|](docs/zh-CN/|g' docs/zh-CN/reference/http-api.md > "$DIST_DIR/$name/API.md"
  cp -R docs "$DIST_DIR/$name/docs"
  cp THIRD_PARTY_LICENSES/*-LICENSE "$DIST_DIR/$name/THIRD_PARTY_LICENSES/"
  cat >"$DIST_DIR/$name/run-server.sh" <<'EOF'
#!/usr/bin/env bash
DIR="$(cd "$(dirname "$0")" && pwd)"
CONFIG="${EEGDB_CONFIG:-$DIR/eegdb.yaml}"
if [[ ! -f "$CONFIG" ]]; then
  CONFIG="$DIR/config.example.yaml"
fi
exec "$DIR/eegdb" serve --config "$CONFIG"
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
  require_config

  case "$mode" in
    server)
      echo ">> configured servers  config=${CONFIG_FILE}"
      exec "$BINARY" serve --config "$CONFIG_FILE" "$@"
      ;;
    both|http|tcp)
      echo "server protocols are selected by server.http_enabled and server.tcp_enabled in ${CONFIG_FILE}" >&2
      exit 1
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
      exec "$BINARY" import "$edf" --config "$CONFIG_FILE" "$@"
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
      exec "$BINARY" query --study "$study" --channel "$channel" --config "$CONFIG_FILE" "$@"
      ;;
    check)
      exec "$BINARY" check --config "$CONFIG_FILE" "$@"
      ;;
    backup|restore|user|database)
      exec "$BINARY" "$mode" "$@" --config "$CONFIG_FILE"
      ;;
    *)
      echo "unknown run mode: $mode (server|import|query|check|backup|restore|user|database)" >&2
      exit 1
      ;;
  esac
}

cmd_test() {
  setup_go
  echo ">> generate test fixtures (tests/testdata/)"
  CGO_ENABLED=1 go run ./tests/gentestfixtures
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
  $0 generate           Regenerate Swagger, Protobuf bindings, and TCP fixtures
  $0 sync-python-protocol
                        Regenerate and copy v1 artifacts to eegdb-studio
  $0 check-python-protocol
                        Verify eegdb-studio v1 artifacts without changes
  $0 swagger            Regenerate docs/ (swag init)
  $0 build              Swagger + compile to $BINARY
  $0 package            Build + dist tarball under $DIST_DIR/
  $0 run server         Start protocols enabled in eegdb.yaml
  $0 run import --edf F
  $0 run query --study ID --channel LABEL
  $0 run check
  $0 run backup DEST
  $0 run restore SOURCE
  $0 user create ADMIN_NAME --password-stdin
  $0 test [go test args...]
  $0 clean              Remove bin/ and dist/

Examples:
  cp config.example.yaml eegdb.yaml
  $0 build
  $0 run server
  EEGDB_CONFIG=/path/to/eegdb.yaml $0 run server
  $0 run import --edf /data/rec.edf
  $0 package

Repo: $ROOT
EOF
}

main() {
  local cmd="${1:-help}"
  shift || true
  case "$cmd" in
    generate) cmd_generate "$@" ;;
    sync-python-protocol) cmd_sync_python_protocol "$@" ;;
    check-python-protocol) cmd_check_python_protocol "$@" ;;
    swagger) cmd_swagger "$@" ;;
    build) cmd_build "$@" ;;
    package|pack) cmd_package "$@" ;;
    run) cmd_run "$@" ;;
    user|database) cmd_run "$cmd" "$@" ;;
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
