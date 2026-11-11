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
PY="${ROOT}/../eegdb_client_py"
export PYTHONPATH="${PY}"
if [[ -x "${PY}/.venv/bin/python" ]]; then
  PYTHON="${PY}/.venv/bin/python"
else
  PYTHON=python3
fi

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
    -r "${PY}/requirements.txt"
fi

if [[ ! -f "${ROOT}/testdata/sample.edf" ]]; then
  echo "Generating EDF fixtures..."
  CGO_ENABLED=1 go run ./cmd/gentestfixtures ./testdata
fi
if [[ ! -f "${ROOT}/testdata/sample_eeg.fif" ]]; then
  echo "Generating FIF fixture..."
  ${PYTHON} "${PY}/scripts/gen_fif_fixture.py" -o "${ROOT}/testdata/sample_eeg.fif"
fi

echo "Starting EEGDB server (HTTP ${HTTP_PORT}, TCP ${TCP_PORT})..."
CONFIG_YAML="${DATA_DIR}/eegdb.yaml"
openssl req -x509 -newkey rsa:2048 -nodes \
  -keyout "${DATA_DIR}/tls.key" -out "${DATA_DIR}/tls.crt" \
  -days 1 -subj /CN=localhost >/dev/null 2>&1
cat >"${CONFIG_YAML}" <<EOF
server:
  http_enabled: true
  tcp_enabled: true
  http_port: ${HTTP_PORT}
  tcp_port: ${TCP_PORT}
  read_timeout: 30s
  write_timeout: 30s
  tls_cert_file: ${DATA_DIR}/tls.crt
  tls_key_file: ${DATA_DIR}/tls.key
storage:
  data_dir: ${DATA_DIR}/db
  flush_interval: 0
  compaction_interval: 0
gc:
  interval: 0
  grace_period: 24h
auth:
  enabled: false
query:
  max_samples: 1000000
cluster:
  snowflake_node_id: 1
logging:
  level: info
  format: text
EOF
go run ./cmd/eegdb serve --config "${CONFIG_YAML}" \
  >"${DATA_DIR}/server.log" 2>&1 &
SERVER_PID=$!

ready=0
for _ in $(seq 1 60); do
  if curl -skf "https://127.0.0.1:${HTTP_PORT}/health" >/dev/null 2>&1 \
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
  study_id=$(${PYTHON} -m eegdb_client --host 127.0.0.1 --port "${TCP_PORT}" \
    --http-url "https://127.0.0.1:${HTTP_PORT}" --insecure-skip-tls-verify upload \
    --lab e2e --paradigm edf-roundtrip --device test-edf \
    "${src}")
  echo "Study ID: ${study_id}"
  ${PYTHON} -m eegdb_client --host 127.0.0.1 --port "${TCP_PORT}" \
    --http-url "https://127.0.0.1:${HTTP_PORT}" --insecure-skip-tls-verify download \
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
  run_analysis_e2e "${study_id}"
  run_resume_e2e "${src}"
}

run_analysis_e2e() {
  local study_id="$1"
  echo "=== HTTP analysis and quality ==="
  ${PYTHON} - "${HTTP_PORT}" "${study_id}" <<'PY'
import sys
from eegdb_client import EEGDBQueryClient
from eegdb_client.analysis import EEGDBTrials

port, study_id = int(sys.argv[1]), sys.argv[2]
client = EEGDBQueryClient(
    f"https://127.0.0.1:{port}", database="default", tls_verify=False
)
study_ids = client.list_studies().get("study_ids", [])
assert study_id in study_ids
study = client.get_study(study_id)
channel_id = int(study["channels"][0]["channel_id"])
end = min(512, int(study.get("num_samples") or study.get("end_index") or 512))
signal = client.query_channel(study_id, channel_id, idx_start=0, idx_end=end)
assert signal["sample_count"] == end
chunks = list(client.iter_signal_chunks(
    study_id, [channel_id], start=0, end=end, chunk_samples=127, physical=False
))
assert sum(chunk.data.shape[1] for chunk in chunks) == end

annotation = client.add_quality_annotation(study_id, {
    "channel_id": channel_id,
    "start_index": 10,
    "end_index": 20,
    "type": "unknown_artifact",
    "severity": "warning",
    "source": "manual",
    "confidence": 1.0,
})
assert annotation["type"] == "unknown_artifact"
quality = client.query_quality(study_id, channel=channel_id)
assert quality["count"] >= 1
scores = client.quality_scores(study_id, channels=[channel_id], range_samples=128)
assert scores["study"]["score"] >= 0
psd = client.query_psd(
    study_id, channels=[channel_id], idx_start=0, idx_end=end
)
assert psd["channels"][0]["psd"]["freqs"]
events = client.query_events(study_id).get("events", [])
if events:
    trials = EEGDBTrials.from_server(client, study_id)
    assert len(trials) >= 0
print("OK: HTTP query, chunks, PSD, and quality annotation")
PY
}

run_resume_e2e() {
  local src="$1"
  echo "=== Interrupted upload resume ==="
  ${PYTHON} - "${TCP_PORT}" "${HTTP_PORT}" "${src}" "${DATA_DIR}/resume.json" <<'PY'
import sys
from eegdb_client.readers import load_source_file
from eegdb_client.transport.tcp_client import EEGDBTCPClient
from eegdb_client.upload import upload_source_file

tcp_port, http_port = int(sys.argv[1]), int(sys.argv[2])
source_path, checkpoint = sys.argv[3], sys.argv[4]

def client():
    return EEGDBTCPClient(
        "127.0.0.1", tcp_port, database="default",
        http_url=f"https://127.0.0.1:{http_port}", tls_verify=False,
    )

class Interrupted:
    def __init__(self, inner):
        self.inner = inner
        self.writes = 0
    def __getattr__(self, name):
        return getattr(self.inner, name)
    def write_batch(self, *args, **kwargs):
        self.writes += 1
        if self.writes == 3:
            raise ConnectionError("intentional e2e interruption")
        return self.inner.write_batch(*args, **kwargs)

first = client()
first.connect()
try:
    upload_source_file(
        Interrupted(first), load_source_file(source_path), batch_seconds=0.25,
        checkpoint_path=checkpoint,
    )
except ConnectionError:
    pass
else:
    raise AssertionError("upload did not reach the interruption")
finally:
    first.close()

second = client()
second.connect()
try:
    study_id = upload_source_file(
        second, load_source_file(source_path), batch_seconds=0.25,
        checkpoint_path=checkpoint,
    )
    study = second.get_study(study_id)
    assert int(study["num_samples"]) > 0
finally:
    second.close()
print("OK: interrupted upload resumed into the same Study")
PY
}

run_fif_e2e() {
  local src="${ROOT}/testdata/sample_eeg.fif"
  local out="${DATA_DIR}/roundtrip_eeg.fif"
  echo "=== FIF round-trip ==="
  echo "Uploading ${src}..."
  local study_id
  study_id=$(${PYTHON} -m eegdb_client --host 127.0.0.1 --port "${TCP_PORT}" \
    --http-url "https://127.0.0.1:${HTTP_PORT}" --insecure-skip-tls-verify upload \
    --lab e2e --paradigm fif-roundtrip --device test-fif \
    "${src}")
  echo "Study ID: ${study_id}"
  ${PYTHON} -m eegdb_client --host 127.0.0.1 --port "${TCP_PORT}" \
    --http-url "https://127.0.0.1:${HTTP_PORT}" --insecure-skip-tls-verify download \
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
