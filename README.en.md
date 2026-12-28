# EEGDB Server

[简体中文](README.md) · [Quick start](#quick-start) · [Documentation](#documentation)

**EEGDB Server is a network database service for EEG, MEG and other multichannel signals.** Clients use persistent TCP Protobuf connections to select a database, upload signals, query waveforms and read frozen datasets. The server manages multiple EEGDB Storage databases with account grants and auditing.

[TCP protocol](docs/en/tcp-protocol/README.md) · [Clients](docs/en/clients/README.md) · [Deployment](docs/en/deploy/README.md) · [Permissions](docs/en/security/access.md) · [Configuration](config.example.yaml)

## When to use Server

A sleep lab has two cohorts. Acquisition staff upload recordings, scorers work on one project and analysts extract training windows from a fixed version. The server owns the database directories. Individual logins let administrators grant project access and trace operations.

| Need | Embedded Storage | Server |
| --- | --- | --- |
| Open a database | The application holds a local instance | A service manages databases selected by request or connection |
| Access | The application controls callers and files | Global accounts with per-database grants |
| Participants | Standalone or explicitly shared registry | Shared Catalog across databases |
| Migration | Back up a local database | Restore a database or an entire deployment |

## Features

- **Multiple databases** — Isolate studies, channels, labels and snapshots. Create, inspect and back up databases with offline commands.
- **Signal transfer** — Upload typed batches and query by index or time. Use coverage spans to identify missing samples.
- **Research** — Separate user accounts from participants, version personal labels and publish consensus after blinded review.
- **Operations** — Bound query work, correlate access and audit logs and diagnose problems using metrics and integrity checks.

## Architecture

```mermaid
flowchart TD
    S[Studio] --> T[TLS TCP]
    C[Client] --> T
    H[Optional HTTPS] -.-> A
    T --> A[Session and permission checks]
    A --> M[Database manager]
    M --> D1[Storage: sleep]
    M --> D2[Storage: eeg]
    D1 --> R[Shared Catalog]
    D2 --> R
    A --> L[Audit log]
```

TCP selects a database during the handshake and releases the lease on disconnect. Use a separate `catalog_only` connection for discovery. See [request lifecycle](docs/en/internals/architecture.md).

## Quick start

Use Go 1.25, a C compiler for CGO, Git and Make. Start in an empty directory. Skip the first block if the three repositories already share a parent.

```bash
git clone https://github.com/EEG-DB/eeg-db.git
git clone https://github.com/EEG-DB/eegdb-storage.git
git clone https://github.com/EEG-DB/eegdb-codec.git
```

```bash
if [ -f go.work ]; then
    go work use ./eeg-db ./eegdb-storage ./eegdb-codec
else
    go work init ./eeg-db ./eegdb-storage ./eegdb-codec
fi
cd eeg-db
make build
test -e eegdb.yaml || cp config.example.yaml eegdb.yaml
./bin/eegdb --config eegdb.yaml serve
```

Create the global administrator at the first interactive start. The example allows loopback addresses and enables TCP on 8081. Keep the process running. In Studio on the same host choose the server connection, enter `localhost:8081` and sign in to `default`.

### Verify the TCP connection

Leave the server running. Open another terminal in `eeg-db` and choose one example. Replace `demo` with a writer on your test database and enter the password when prompted. Both examples verify `localhost:8081` against `data/tls/ca.crt`. Each run creates and retains one synthetic recording.

**[Go](examples/tcp/go/main.go)**

```bash
go run ./examples/tcp/go -user demo -database default
```

**[Python 3.10+](examples/tcp/python/quickstart.py)**

```bash
python3 -m venv .venv
.venv/bin/python -m pip install -r examples/tcp/python/requirements.txt
.venv/bin/python examples/tcp/python/quickstart.py --user demo --database default
```

The clients print the assigned study ID and the following result. They also verify coverage of all four positions in `[0,4)`, including a recorded zero at index 1.

```text
verified: [12, 0, -8, 9]
```

## TCP Protobuf protocol

After TLS negotiation, select a database with `HandshakeRequest`. Authenticate with credentials or an access token when requested. Repeat the same `database_id` on each request, match responses by `request_id` and reconnect to switch databases.

```mermaid
sequenceDiagram
    participant C as Client
    participant S as Server
    C->>S: TLS + HandshakeRequest
    S-->>C: HandshakeResponse
    opt auth_required
        C->>S: AuthRequest
        S-->>C: AuthResponse
    end
    C->>S: CreateStudyRequest
    S-->>C: CreateStudyResponse (study_id)
    C->>S: WriteBatchRequest
    S-->>C: WriteBatchResponse (written)
    C->>S: QueryChannelRequest
    S-->>C: QueryChannelResponse (samples_le, spans)
    C->>S: CloseRequest
```

### Message framing

```text
EDB (3 bytes) | length (uint32 LE) | Envelope (length bytes) | CRC32C (uint32 LE)
```

The length covers the serialized Envelope only, from one byte to 64 MiB. CRC32C covers the magic, length and body. An Envelope carries version 1, a request ID, a database ID and one message body.

[Schema](proto/eegdb/v1/protocol.proto) · [Golden frames](tests/testdata/tcp_protobuf_v1/README.en.md) · [Message catalog](docs/en/reference/tcp-protobuf.md)

### Session and request types

| Task | Messages |
| --- | --- |
| Sessions | `HandshakeRequest`, `AuthRequest`, `HeartbeatRequest`, `CloseRequest` |
| Find studies | `ListStudiesRequest`, `SearchStudiesRequest`, `GetStudyRequest` |
| Acquisition events | `WriteEventsRequest`, `ReadEventsRequest` |
| Research | `PersonRequest`, `DuplicatesRequest`, `AnnotationRequest`, `DatasetRequest` |

The server rechecks accounts and grants on each request. When idle expiry is enabled, heartbeats can keep a session active. Send `CloseRequest` and close the connection when finished.

## Writing and reading signals

The examples create a 256 Hz F3 channel and send four little-endian INT16 values in `samples_le`. Use the returned `study_id` and channel 0, then check `written=4` before querying.

| Type | Wire container | Bytes per sample |
| --- | --- | ---: |
| INT16 | int16 | 2 |
| INT24 | int32 | 4 |
| FLOAT32 | float32 | 4 |
| FLOAT64 | float64 | 8 |
| INT64 | int64 | 8 |

| Goal | TCP request | Result handling |
| --- | --- | --- |
| Inspect a waveform | `QueryChannelRequest` | Use indices or relative microseconds |
| Download a recording | `ReadBatchRequest` | Advance by `next_index` |
| Transfer compressed blocks | `ReadCompressedBatchRequest` | Verify payload version and decode by algorithm ID |
| Extract training samples | `WindowsRequest` | Request multiple windows with an optional snapshot ID |

### Compressed transfer

The server reads the requested range from Storage and encodes it with Codec. Verify `payload_version=1`, decode `compressed_data` using the returned `compression_algorithm`, type and count, then position samples by `spans`. Advance by `next_index` even on empty pages until `done`.

### Resuming a transfer

1. Save the assigned study ID and last acknowledged position per channel. Reconnect to the original database.
2. Request coverage with `GetStudyRequest.include_coverage=true`. A timeout can occur after a successful write.
3. Resume TCP uploads in `importing` state. Check the source and transfer token, fill missing ranges and reconcile events separately.
4. Check counts, flush results and coverage before setting `ready`. See the [upload guide](docs/en/write-data/README.md).

## Managing databases

Stop the service before running these commands in its working directory. Choose an unused database name.

```bash
./bin/eegdb database list
./bin/eegdb database create sleep
./bin/eegdb --database sleep check
```

Restart the service and assign grants after checking the new database. Single-database commands prefer `--database` over `EEGDB_DATABASE` and otherwise use `default`.

```text
data/
├── accounts/
├── catalog/catalog.db
├── databases/
│   ├── default/
│   └── sleep/
├── tls/
└── audit.log
```

## Accounts and grants

| Access | Actions | Conditions |
| --- | --- | --- |
| read | Query signals, snapshots and pseudonymous assignments | Granted database and visible versions only |
| write | Upload, publish labels and freeze datasets | Ownership, task and split checks still apply |
| Global administrator | Manage users, grants and identity decisions | Use individual credentials |

[Provision grants](docs/en/security/access.md) and check the database list with the target account. Protect directories and backups separately since processes with filesystem access bypass network grants.

## Configuration

Configuration lookup follows `--config`, `EEGDB_CONFIG` and `./eegdb.yaml`. Merge these selected [example settings](config.example.yaml) into existing sections.

```yaml
server:
  http_enabled: false
  tcp_enabled: true
  tcp_port: 8081
  allowed_ips:
    - 127.0.0.1
    - ::1
storage:
  data_dir: ./data
query:
  max_samples: 1000000
  max_concurrent: 16
```

Use a fixed working directory so relative paths resolve consistently. Verify allowed addresses and certificate hostnames before remote access. Distribute the public CA as described in [TLS deployment](docs/en/security/tls.md).

## Research workflow

1. Retain the server-issued Study ID. Verify coverage and events after upload.
2. Administrators [verify assignments](docs/en/research/people.md). Researchers [check duplicates](docs/en/research/duplicates.md).
3. Assign at least two annotators. Collect submissions and [publish consensus](docs/en/research/annotations.md).
4. Keep each participant in one split, send explicit `split` values and use the [snapshot ID](docs/en/research/datasets.md) for repeatable reads.

## Performance, logging and audit

A 30-second window with 16 channels at 256 Hz costs 122,880 samples. Eight windows consume 983,040 of the example million-sample budget. Send the ninth separately. Overlap and gaps count at requested width.

[Trace slow requests](docs/en/operations/observability.md) with TCP `connection_id` and `request_id`. Compare client elapsed time with server duration and record concurrency, encoding and returned bytes.

[TCP errors and recovery](docs/en/tcp-protocol/errors.md) · [Troubleshoot connections](docs/en/operations/troubleshooting.md)

## Backup and recovery

Single-database restores preserve the original Catalog binding. For a deployment, stop the service, run `backup-all` and restore with `restore-all` into an isolated empty root. Retain accounts, configuration, certificates, cold data and audit records separately.

Follow the [recovery rehearsal](docs/en/operations/backup.md) and check integrity, assignments and a frozen window in every database before switching.

## Optional HTTP API

HTTP is disabled by default. For account administration, grants, REST integrations or metrics, set `http_enabled: true` in the existing `server` section and restart. The example HTTPS port is 8080.

[HTTP API and examples](docs/en/reference/http-api.md) · [OpenAPI JSON](docs/swagger.json) · [YAML](docs/swagger.yaml)

## Documentation

| Section | What you can do |
| --- | --- |
| [Get started](docs/en/get-started/README.md) | Build, start and verify a local instance |
| [Concepts](docs/en/concepts/README.md) | Distinguish accounts, databases, studies and people |
| [Deployment](docs/en/deploy/README.md) | Choose a data root and connect remotely |
| [Manage databases](docs/en/manage/README.md) | Create and inspect databases offline |
| [Security](docs/en/security/README.md) | Configure certificates, users, grants and sessions |
| [Write data](docs/en/write-data/README.md) | Upload signals and events and resume transfers |
| [Query data](docs/en/query-data/README.md) | Read live or frozen windows in batches |
| [Research](docs/en/research/README.md) | Register participants, review labels and freeze versions |
| [TCP protocol](docs/en/tcp-protocol/README.md) | Framing, handshake, authentication, transfer and errors |
| [Clients](docs/en/clients/README.md) | Connect over TCP with Go or Python |
| [Operations](docs/en/operations/README.md) | Monitor, back up, recover and troubleshoot |
| [Reference](docs/en/reference/README.md) | Look up routes, protocols, limits and settings |
| [Tutorials](docs/en/tutorials/README.md) | Take a recording from upload to review |
| [Internals](docs/en/internals/README.md) | Trace requests, leases and tests |
| [Benchmarks](docs/en/benchmarks/README.md) | Separate transport overhead from storage costs |

## EEGDB ecosystem

| Project | Use |
| --- | --- |
| [Codec](https://github.com/EEG-DB/eegdb-codec) | Encode and decode signal blocks |
| [Storage](https://github.com/EEG-DB/eegdb-storage) | Embed a local database |
| [Server](https://github.com/EEG-DB/eeg-db) | Share multiple databases over the network |
| [Studio](https://github.com/EEG-DB/eegdb-studio) | Import files, review waveforms and score recordings |

## Development and testing

```bash
make build
make test
python3 -m venv .venv
.venv/bin/python -m pip install -r examples/tcp/python/requirements.txt
.venv/bin/python scripts/check_docs.py --examples
```

[Tests and generation](docs/en/internals/testing.md)

[Maintenance and path migration](docs/en/contributing.md)

## License

[PolyForm Noncommercial 1.0.0](LICENSE) · [Commercial licensing](COMMERCIAL_LICENSE.md)
