# EEGDB test layout

EEGDB uses the standard Go hybrid test layout.

## Unit and package tests

Tests for one package stay beside the implementation as `*_test.go`. These
cover parsers, codecs, algorithms, internal state transitions, boundary
conditions, and package-private behavior.

Run them with:

```bash
go test ./pkg/... ./cmd/...
```

## Integration tests

Cross-component and black-box protocol tests live under `tests/integration`:

```text
tests/integration/
├── httpapi/   # HTTP CRUD, queries, import/export, metrics and diagnostics
└── tcpapi/    # TCP connection and protocol round trips
```

Shared databases, servers, clients, fixtures, and log capture belong in the
root `testing` package rather than being copied into each test suite.

Run integration tests with:

```bash
go test ./tests/integration/...
```

Run everything with:

```bash
go test ./...
```

To attribute black-box integration coverage back to the server packages, use:

```bash
go test -covermode=atomic -coverpkg='./pkg/...,./cmd/eegdb' -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

CI enforces a 60% aggregate coverage floor for the production packages.

Static binary fixtures remain under the root `testdata` directory. Tests
should prefer `t.TempDir()` for generated databases and temporary artifacts.
