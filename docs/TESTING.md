# EEGDB Testing Guide

This document describes the tests that exist in the current repositories and
how to run them. Storage implementation tests belong to the independent
[`eegdb-storage`](https://github.com/eegdb/eegdb-storage) module; its packages
are under Go's `internal/` boundary and cannot be imported by EEGDB or other
external modules. Run those tests from the storage checkout.

## Requirements

- Go 1.25 or newer.
- `gcc` and `CGO_ENABLED=1` for native EDF/WavPack dependencies.
- Python 3 and the sibling `eegdb_client_py` checkout for Python protocol synchronization
  and uploader end-to-end tests.

## Run EEGDB tests

Run unit and black-box integration tests (the target regenerates test fixtures):

```sh
make test
```

Run only Go package tests without regenerating fixtures:

```sh
make test-unit
```

Run HTTP/TCP integration tests, protocol tests, or the race suite:

```sh
make test-integration
make test-protocol
make test-race
```

`make test-integration` generates fixtures before execution. `make test-protocol`
checks the HTTP/TCP frame and payload packages without starting a listener.

## Run storage tests

From the `eegdb-storage` repository:

```sh
go test ./... -count=1
```

Storage tests cover the module-root Store facade and the internal database,
metadata, WAL/MemTable, SSTable, EDF import/export, quality, cold-storage,
maintenance, and logging implementations. Use `go test -race ./...` when
checking concurrent storage changes. Implementation package paths such as
`internal/db` are module-private and are not supported import paths for clients.

## Python protocol and end-to-end checks

The Python client contains generated Protobuf bindings and golden TCP frames
that must match EEGDB's `proto/eegdb/v1/protocol.proto`:

```sh
make check-python-protocol
make e2e-uploader-edf
```

Use `make sync-python-protocol` only when intentionally regenerating and
synchronizing those artifacts. The end-to-end target requires the sibling
Python client environment and generated fixtures. Set `PYTHON` for the protocol targets if Python 3 uses a different executable name.

## Benchmarks

Storage benchmarks live in `eegdb-storage`. The current database benchmarks
can be run with:

```sh
cd /path/to/eegdb-storage
go test -bench=. -benchmem ./internal/db
```

The compression comparison utility lives in `eegdb-storage/cmd/compare-compression`; run it from the storage module to exercise its public import and EDB reader APIs.

## Test ownership

| Area | Repository / location | What it exercises |
|---|---|---|
| HTTP and TCP handlers, auth, middleware, frame parsing | EEGDB `internal/transport/{httpapi,tcpapi}` | Transport validation and protocol behavior |
| Cross-layer HTTP and TCP behavior | EEGDB `tests/integration/{httpapi,tcpapi}` | Server startup, authentication, upload, query, analysis, and administration |
| Application use cases and bootstrap | EEGDB `internal/application`, `internal/bootstrap` | Service composition and transport-independent behavior |
| Storage API and persistence internals | `eegdb-storage` root and `internal/` | Store behavior, WAL recovery, concurrency, file formats, imports, maintenance |
| Wire schema and shared TCP fixtures | EEGDB `proto/eegdb/v1` plus Python client generated files | Protobuf compatibility and golden frames |
