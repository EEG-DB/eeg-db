# EEGDB

[代码调用链导读](docs/CODE_CALL_CHAIN.zh-CN.md)

[中文说明](README.zh-CN.md)

EEGDB is a specialized time-series database for EEG recordings. It stores
study-centered metadata, dense multi-channel signal data, events, and EDF/BDF
imports in an SSTable-based storage engine designed for neuroscience research
workloads.

EEGDB is intended for research teams that need to organize multi-channel
recordings, events, and study metadata, then query them through APIs or Python
tools. The current release focuses on single-node deployments. Check the
[roadmap](docs/ROADMAP.md) if you need multi-node high availability or
distributed scaling.

## License

EEGDB uses [Apache License 2.0](LICENSE) (SPDX: `Apache-2.0`), an OSI-approved
open-source license. Redistributions must retain the license and applicable
copyright notices; modified files must carry notices describing the changes.

## What It Does

- Stores each recording as a searchable `Study` with lab, paradigm, device,
  subject/session, and custom attributes.
- Imports and exports EDF, EDF+, BDF, and BDF+ through
  [go-edflib](https://github.com/eegdb/go-edflib), including EDF+ annotations.
- Supports HTTP and TCP ingestion for real-time or client-side converted data.
- Stores `INT16`, `INT24`, `FLOAT32`, `FLOAT64`, `INT64`, and `EVENT` channel
  data.
- Uses SSTable files with WAL, MemTable flush, background compaction,
  tombstones, retention, and delayed storage GC.
- Includes multiple compression paths: Delta+BitPack, predictive Rice,
  multi-channel Rice, Gorilla, FLAC, WavPack, LZ4, Zstd, DCT/DWT lossy options,
  and event dictionary encoding.
- Provides indexed range reads, downsampling, physical value conversion,
  multi-channel queries, event queries, Arrow export, NumPy helpers, and a
  PyTorch dataset example.
- Supports Argon2id account passwords, HTTPS login, global identities,
  per-database read/write grants, short-lived tokens, and TLS-protected HTTP/TCP transport.
- Provides admin endpoints for metrics, runtime logging, integrity checks,
  compaction, account management, backup, restore, and cold-tier offload.

## Current Status

The single-node research database path is implemented. Event, trial, epoch,
ERP, PSD / band-power, and quality-analysis APIs are available. Remaining
tracked work lives in [docs/ROADMAP.md](docs/ROADMAP.md):

- Python EEG format and BIDS dataset adapters
- Longer-term distributed / enterprise work

## Requirements

- Go 1.25 or newer
- `gcc` and `CGO_ENABLED=1` for EDFlib and WavPack native code
- Bash for helper scripts
- Python 3.10+ for the optional uploader / client tools

Fresh clones also need WavPack C headers under
the `github.com/eegdb/eegdb-codec` module, which vendors the required WavPack C headers.

The project is split across four repositories: the
[server](https://github.com/eegdb/eegdb),
[embedded storage library](https://github.com/eegdb/eegdb-storage),
[codec library](https://github.com/eegdb/eegdb-codec), and
[Python network client](https://github.com/eegdb/eegdb_client_py). The server
resolves storage and codec as versioned Go modules. Python and .NET developers
can use the embedded storage project without running this server.

## Quick Start

```bash
make build
cp config.example.yaml eegdb.yaml
openssl req -x509 -newkey rsa:4096 -nodes -keyout tls.key -out tls.crt -days 365 -subj /CN=localhost
./bin/eegdb serve --config eegdb.yaml
```

This certificate is for local evaluation only. Add `--cacert ./tls.crt` to
`curl` commands when calling the local HTTPS API. For other machines, configure
a certificate trusted by clients and set `server.tls_cert_file` and
`server.tls_key_file` accordingly.

On the first interactive start, EEGDB prompts for the initial global
administrator username and a non-echoed password before opening any listener.

`serve` is the default command. The configuration path is resolved from
`--config`, then `EEGDB_CONFIG`, then `./eegdb.yaml`.

The process data directory is a Server root. Each Database has an independent
SQLite catalog, WAL, and SSTable tree under `databases/<name>`. The `default`
Database is created with a new Server root. Manage additional Databases while
the server is stopped:

```bash
./bin/eegdb database create research --config eegdb.yaml
./bin/eegdb database list --config eegdb.yaml
./bin/eegdb database delete research --config eegdb.yaml
```

Database names contain letters, digits, `-`, or `_`, start with a letter or
digit, and are at most 64 characters. The `default` Database cannot be deleted.
HTTP requests, TCP sessions, and background admin jobs hold runtime leases, so
a Database cannot be closed or deleted while work is using it.

The enabled protocols and their ports are configured under `server` in
`eegdb.yaml`. The example configuration enables both protocols:

- HTTPS API: `https://localhost:8080`
- TLS TCP binary protocol: `localhost:8081`
- Swagger UI: `https://localhost:8080/swagger/index.html`

The helper script exposes the same workflow:

```bash
./scripts/eegdb.sh build
./scripts/eegdb.sh run server
./scripts/eegdb.sh package
```

Build the optional Python read codec from the codec repository for local decode:

```bash
git clone https://github.com/eegdb/eegdb-codec.git
cd eegdb-codec
make codec-wheel
python -m pip install dist/python/eegdb_codec-*.whl
```

## Import An EDF/BDF File

CLI import:

```bash
./bin/eegdb import /path/to/recording.edf --database research --config eegdb.yaml
```

HTTP import:

```bash
curl -X POST https://localhost:8080/api/v1/databases/default/import/edf \
  -F "file=@/path/to/recording.edf" \
  -F "lab=NeuroLab" \
  -F "paradigm=RestingState"
```

The server assigns the `study_id` and returns it in the response.

## Query Data

Query one channel by index:

```bash
curl "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/channels/0/data?idx_start=0&idx_end=1024"
```

Return physical values in microvolts:

```bash
curl "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/channels/0/data?idx_start=0&idx_end=1024&physical=1"
```

Downsample on read:

```bash
curl "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/channels/0/data?downsample=8&method=mean"
```

Query multiple channels:

```bash
curl "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/channels/data?ids=0,1,2&idx_start=0&idx_end=1024"
```

Re-reference at query time:

```bash
# Channel 0 minus reference channel 1
curl "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/channels/0/data?idx_start=0&idx_end=1024&reference=1"

# Channel 0 minus the average of channels 1 and 2
curl "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/channels/0/data?idx_start=0&idx_end=1024&reference=1,2"
```

Query events:

```bash
curl "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/events?start=0&end=10000000"
```

Export EDF:

```bash
curl -X POST https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/export \
  -o exported.edf
```

## Write Streaming Data

Create a study:

```bash
curl -X POST https://localhost:8080/api/v1/databases/default/studies \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Realtime EEG",
    "attributes": {"lab": "NeuroLab", "paradigm": "monitoring"},
    "channels": [
      {
        "channel_id": 0,
        "label": "Cz",
        "type": "EEG",
        "unit": "uV",
        "data_type": 1,
        "sample_rate": 256,
        "physical_min": -500,
        "physical_max": 500,
        "digital_min": -32768,
        "digital_max": 32767
      }
    ]
  }'
```

Batch write samples:

```bash
curl -X POST "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/batch?channel=0" \
  -H "Content-Type: application/json" \
  -d '{"start_index":0,"values":[10,11,12,13,14]}'
```

Flush in-memory data:

```bash
curl -X POST https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/flush
```

For high-throughput ingestion, use the TCP protocol documented in
[docs/TCP_UPLOAD.md](docs/TCP_UPLOAD.md). The Python uploader can read EDF/FIF
locally and stream converted channel data to the server.

## Python Tools

The Python client lives in the separate
[eegdb_client_py repository](https://github.com/eegdb/eegdb_client_py), which includes:

- `eegdb_client/`: desktop GUI plus TCP upload/download CLI
- `examples/http_api_demo.py`: HTTP client helpers for upload, query, download,
  NumPy conversion, and EDF reconstruction
- `examples/pytorch_chunk_dataset.py`: PyTorch sliding-window dataset example

Clone the client repository and install its optional dependencies as described
in its README:

```bash
git clone https://github.com/eegdb/eegdb_client_py.git
cd eegdb_client_py
python -m venv .venv
source .venv/bin/activate
pip install -r requirements.txt
```

PyTorch users can start from
[pytorch_chunk_dataset.py](https://github.com/eegdb/eegdb_client_py/blob/main/examples/pytorch_chunk_dataset.py).

After cloning the Python client repository separately and installing its
dependencies as described in its README, download over TCP and write local
research formats:

```bash
python -m eegdb_client --host 127.0.0.1 download STUDY_ID \
  --format npz \
  --local-decode \
  --codec lz4 \
  -o subject01.npz
```

`--local-decode` downloads compressed TCP batches and calls the `eegdb-codec`
native read codec locally from Python. Output formats include `edf`, `bdf`,
`fif`, and `npz`.

## Configuration

Copy [config.example.yaml](config.example.yaml) to `eegdb.yaml`. Important
sections:

| Section | Purpose |
|---------|---------|
| `server` | HTTP/TCP ports, timeouts, IP allowlist |
| `storage` | data directory, MemTable, block sizing, flush, compaction, codecs |
| `query` | HTTP sample limits, concurrent query limits, request timeout |
| `gc` | storage GC interval, grace period, retention days |
| `cold_storage` | local or S3-compatible L2+ SSTable offload |
| `auth` | account auth and short-lived access-token TTL (enabled by default) |
| `cluster` | Snowflake node ID for generated study/job IDs |
| `logging` | text/JSON logs and performance logging thresholds |

Runtime logging can be changed without restarting:

```bash
curl -X PUT https://localhost:8080/api/v1/process/admin/logging \
  -H "Content-Type: application/json" \
  -d '{"level":"debug","perf_enabled":true,"perf_verbose":true}'
```

## Authentication

Auth is enabled by default. To disable it explicitly (development environments
only), set:

```yaml
auth:
  enabled: false
```

Disabling authentication opens database data APIs for development. Account login,
account management, metrics, runtime logging, and pprof return `503`; process
administration is never granted to anonymous callers.

Set `server.tls_cert_file` and `server.tls_key_file`. On the first interactive
start, `serve` prompts for the initial global administrator username, password,
and password confirmation. For non-interactive deployment, run the one-time
bootstrap command before starting the service; password input is accepted only
from stdin:

```bash
printf '%s\n' 'change-this-admin-password' | ./bin/eegdb user create ADMIN_NAME --password-stdin --config eegdb.yaml
```

User identities are global. `admin` can access every database plus all process
and account-management interfaces. Ordinary users receive `read` or `write`
permission separately for each database; no grant means no access.

After startup, the initial administrator creates ordinary users and manages their
database grants through the authenticated `/api/v1/admin/users` API; see
[API.md](API.md) for complete examples.

Clients post the account password to the global HTTPS `/api/v1/auth/login` endpoint,
then send `Authorization: Bearer <access_token>`. TCP clients obtain that token
over HTTPS and submit it in the TLS handshake `AuthRequest`. Tokens expire after
`auth.access_token_ttl` (default `15m`, maximum `24h`) and stop working immediately
when the account is disabled, its password changes, or the signing key is rotated.
Each login creates an independently revocable server-side session; clients can
log out and administrators can list or revoke individual sessions.
Database grant changes are checked on every request and therefore affect existing
tokens immediately. Login is bounded by request size, concurrency, and failure
rate. The account directory is restricted to the service owner. See
[API.md](API.md) and [the migration guide](docs/AUTH_MIGRATION.md).

```bash
ACCESS_TOKEN=$(curl --fail --cacert ./tls.crt https://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"change-this-admin-password"}' | jq -r .access_token)
```

## Operations

Health, metrics, and inspection:

```bash
curl https://localhost:8080/health
curl --cacert ./tls.crt https://localhost:8080/metrics -H "Authorization: Bearer $ACCESS_TOKEN"
./bin/eegdb check --config eegdb.yaml
curl "https://localhost:8080/api/v1/databases/default/admin/check?async=1&quick=1"
curl -X POST "https://localhost:8080/api/v1/databases/default/admin/jobs" \
  -H "Content-Type: application/json" \
  -d '{"type":"quality_scan","study_id":"STUDY_ID","detector_options":{"window_samples":512}}'
```

Database catalog, memtable, and SSTable metrics include a `database_id` label
and cover every persisted Database. Accounts, sessions, and the signing key are
global, while database grants and audit details identify the selected database.

Manual compaction:

```bash
curl -X POST "https://localhost:8080/api/v1/databases/default/admin/compact?study_id=STUDY_ID"
```

Backup and restore:

```bash
./bin/eegdb backup ./backup-20260701 --database research --config eegdb.yaml
./bin/eegdb restore ./backup-20260701 --database restored --config eegdb.yaml
```

The restore target Database must not already contain data. One-shot commands
resolve the Database from `--database`, then `EEGDB_DATABASE`, then `default`.

## Use As A Go Library

```go
package main

import (
    "context"
    "log"

    storage "github.com/eegdb/eegdb-storage"
)

func main() {
    ctx := context.Background()
    store, err := storage.Open("./recording-db")
    if err != nil {
        log.Fatal(err)
    }
    defer store.Close()

    study, err := store.ImportEDF(ctx, "/path/to/recording.edf", storage.StudyAttrs{
        Lab: "NeuroLab", Paradigm: "RestingState",
    })
    if err != nil {
        log.Fatal(err)
    }
    samples, err := store.ReadInt16ByIndex(ctx, study.StudyID, 0, 0, 1024)
    if err != nil {
        log.Fatal(err)
    }
    log.Printf("read %d samples", len(samples))
}
```

## Architecture

```text
Study metadata + attributes + channel definitions
    ├── SQLite metadata store and secondary indexes
    ├── MemTable + WAL for live writes
    └── SSTable files (.edb)
        ├── file header
        ├── channel directory
        ├── compressed data blocks
        ├── block/channel indexes
        ├── bloom filters
        └── footer
```

Cold-tier SSTables can be offloaded to local storage or S3-compatible object
storage and pulled back on read.

## Repository Layout

```text
cmd/eegdb/                      CLI and server entry point
cmd/compare-compression/        EDF compression comparison tool
cmd/compare-lossy/              lossy-compression comparison tool
cmd/inspect-edb/                read-only EDB inspection tool
cmd/gentestfixtures/            generated EDF/BDF test data
docs/                           Swagger/OpenAPI and architecture docs
internal/application/           transport-neutral use cases and DTOs
internal/bootstrap/             server dependency composition
internal/transport/httpapi/     HTTP API, middleware, metrics, auth handlers
internal/transport/tcpapi/      TCP binary protocol server
internal/testutil/              server-side test helpers and fixtures
pkg/accountstore/               global account persistence
pkg/audit/                      server and account audit vocabulary
pkg/auth/                       accounts, password hashing, sessions, permissions
pkg/config/                     server configuration and validation
pkg/ipallow/                    network allow-list parsing
pkg/logging/                    process logging and output lifecycle
pkg/requestctx/                 request correlation context helpers
pkg/server/                     database catalog and server lifecycle
github.com/eegdb/eegdb-storage  embedded Store API and server integration facade
github.com/eegdb/eegdb-codec    signal, event, block, lossy, FLAC/WavPack codecs
../eegdb_client_py/             Python GUI/CLI client, HTTP demo, PyTorch example
scripts/                        build, packaging, vendor, and E2E scripts
testdata/                       generated and sample test fixtures
```

## Development

```bash
make test          # generate fixtures, then run all Go tests
make test-race     # race detector
make bench         # compression / SSTable / DB benchmarks
make coverage      # coverage.out and coverage.html
make fmt
make vet
```

Run an EDF/BDF compression comparison:

```bash
go run ./cmd/compare-compression -auto-block recording-1.edf recording-2.edf
```

Every completed run writes a timestamped Excel workbook under
`benchmark-results/`. Use `-report path/to/result.xlsx` to choose the output
path. One invocation produces one workbook for all supplied files. It contains
numeric compression and timing metrics, an input manifest, and a normalized
per-file, per-mode algorithm distribution.

End-to-end uploader tests:

```bash
make e2e-uploader
make e2e-uploader-edf
make e2e-uploader-fif
```

Regenerate Swagger docs:

```bash
make swagger
```

## Documentation

- [API.md](API.md): HTTP/TCP API details, auth, examples
- [DESIGN.md](DESIGN.md): architecture and design notes
- [TESTING.md](TESTING.md): testing strategy
- [docs/QUALITY.md](docs/QUALITY.md): bad-lead and dirty-segment quality layer
- [docs/TCP_UPLOAD.md](docs/TCP_UPLOAD.md): TCP upload protocol
- [docs/EDF_COMPRESSION_BENCHMARK.md](docs/EDF_COMPRESSION_BENCHMARK.md):
  compression benchmark notes
- [docs/ROADMAP.md](docs/ROADMAP.md): remaining roadmap
