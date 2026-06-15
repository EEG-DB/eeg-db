#!/usr/bin/env bash
# End-to-end: EDF + FIF upload/download via TCP. Usage: e2e_uploader.sh [all|edf|fif]
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

MODE="${1:-all}"
case "${MODE}" in
  all|edf|fif) ;;
  *) echo "usage: $0 [all|edf|fif]" >&2; exit 2 ;;
esac

DATA_DIR="$(mktemp -d)"
read -r HTTP_PORT TCP_PORT < <(python3 -c "
import socket
def free():
    s = socket.socket()
    s.bind(('127.0.0.1', 0))
    p = s.getsockname()[1]
    s.close()
    return p
print(free(), free())
")
SERVER_PID=""
PY="${ROOT}/python_client"
export PYTHONPATH="${PY}"
PYTHON=python3

cleanup() {
  if [[ -n "${SERVER_PID}" ]] && kill -0 "${SERVER_PID}" 2>/dev/null; then
    kill "${SERVER_PID}" 2>/dev/null || true
    wait "${SERVER_PID}" 2>/dev/null || true
  fi
  rm -rf "${DATA_DIR}"
}
trap cleanup EXIT

if ! ${PYTHON} -c "import numpy, pyedflib, mne" 2>/dev/null; then
  echo "Installing Python dependencies..."
  ${PYTHON} -m pip install -q --break-system-packages \
    -r "${PY}/eegdb_uploader/requirements.txt"
fi

if [[ ! -f "${ROOT}/testdata/sample.edf" ]]; then
  echo "Generating EDF fixtures..."
  CGO_ENABLED=1 go run ./cmd/gentestfixtures ./testdata
fi
if [[ ! -f "${ROOT}/testdata/sample_eeg.fif" ]]; then
  echo "Generating FIF fixture..."
  ${PYTHON} "${PY}/eegdb_uploader/scripts/gen_fif_fixture.py" -o "${ROOT}/testdata/sample_eeg.fif"
fi

echo "Starting EEGDB server (HTTP ${HTTP_PORT}, TCP ${TCP_PORT})..."
CONFIG_YAML="${DATA_DIR}/eegdb.yaml"
cat >"${CONFIG_YAML}" <<EOF
server:
  http_port: ${HTTP_PORT}
  tcp_port: ${TCP_PORT}
  read_timeout: 30s
  write_timeout: 30s
storage:
  data_dir: ${DATA_DIR}/db
  flush_interval: 0
  compaction_interval: 0
gc:
  interval: 0
  grace_period: 24h
cluster:
  snowflake_node_id: 1
logging:
  level: info
  format: text
EOF
go run ./cmd/eegdb -config "${CONFIG_YAML}" -server -server-tcp \
  >"${DATA_DIR}/server.log" 2>&1 &
SERVER_PID=$!

ready=0
for _ in $(seq 1 60); do
  if curl -sf "http://127.0.0.1:${HTTP_PORT}/health" >/dev/null 2>&1 \
     && ${PYTHON} -c "import socket; socket.create_connection(('127.0.0.1',${TCP_PORT}),1).close()" 2>/dev/null; then
    ready=1
    break
  fi
  sleep 0.5
done
if [[ "${ready}" -ne 1 ]]; then
  echo "Server failed to start. Log:" >&2
  tail -50 "${DATA_DIR}/server.log" >&2 || true
  exit 1
fi

run_edf_e2e() {
  local src="${ROOT}/testdata/sample.edf"
  local out="${DATA_DIR}/roundtrip.edf"
  echo "=== EDF round-trip ==="
  echo "Uploading ${src}..."
  local study_id
  study_id=$(${PYTHON} -m eegdb_uploader --host 127.0.0.1 --tcp-port "${TCP_PORT}" upload \
    --lab e2e --paradigm edf-roundtrip --device test-edf \
    "${src}")
  echo "Study ID: ${study_id}"
  ${PYTHON} -m eegdb_uploader --host 127.0.0.1 --tcp-port "${TCP_PORT}" download \
    "${study_id}" -o "${out}" -f edf
  ${PYTHON} - <<PY
import pyedflib
src = pyedflib.EdfReader("${src}")
dst = pyedflib.EdfReader("${out}")
try:
    assert src.signals_in_file == dst.signals_in_file
    for i in range(src.signals_in_file):
        a = src.readSignal(i)
        b = dst.readSignal(i)
        assert len(a) == len(b), (i, len(a), len(b))
    print("OK: EDF channel count and sample lengths match")
finally:
    src.close()
    dst.close()
PY
}

run_fif_e2e() {
  local src="${ROOT}/testdata/sample_eeg.fif"
  local out="${DATA_DIR}/roundtrip.fif"
  echo "=== FIF round-trip ==="
  echo "Uploading ${src}..."
  local study_id
  study_id=$(${PYTHON} -m eegdb_uploader --host 127.0.0.1 --tcp-port "${TCP_PORT}" upload \
    --lab e2e --paradigm fif-roundtrip --device test-fif \
    "${src}")
  echo "Study ID: ${study_id}"
  ${PYTHON} -m eegdb_uploader --host 127.0.0.1 --tcp-port "${TCP_PORT}" download \
    "${study_id}" -o "${out}" -f fif
  ${PYTHON} - <<PY
import mne
import numpy as np
src = mne.io.read_raw_fif("${src}", preload=True, verbose=False)
dst = mne.io.read_raw_fif("${out}", preload=True, verbose=False)
assert src.ch_names == dst.ch_names
assert src.n_times == dst.n_times
for name in src.ch_names:
    a = src.get_data(picks=[name])[0]
    b = dst.get_data(picks=[name])[0]
    assert a.shape == b.shape
    corr = np.corrcoef(a, b)[0, 1]
    assert corr > 0.99, (name, corr)
assert len(src.annotations) == len(dst.annotations)
print("OK: FIF channels, samples, and annotations match")
PY
}

if [[ "${MODE}" == "all" || "${MODE}" == "edf" ]]; then
  run_edf_e2e
fi
if [[ "${MODE}" == "all" || "${MODE}" == "fif" ]]; then
  run_fif_e2e
fi

echo "E2E uploader test passed (${MODE})."
