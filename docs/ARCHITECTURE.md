# EEGDB Architecture

This document describes the intended package boundaries. New code should follow
these boundaries even while older code is migrated incrementally.

## Entry points

- `cmd/eegdb`: CLI parsing and process startup.
- `cmd/gentestfixtures`: development and test fixture generation.
- `internal/bootstrap`: runtime option mapping and service composition.
- Other `cmd/*` programs are standalone diagnostics or benchmarks.

Command packages should stay thin. Object construction and lifecycle belong in
application bootstrap code rather than transport handlers.

## Transport layer

- `pkg/api/httpapi`: HTTP routing, middleware, request decoding, and response
  encoding. `routes.go` owns API version registration.
- `pkg/api/tcpapi`: TCP listener/session lifecycle and protocol dispatch.
  `dispatch.go` maps authenticated frames to handlers.
- `internal/application`: transport-facing use-case interfaces and DTOs. It
  does not import the concrete database facade.
- `internal/gen/eegdb/v1`: generated Protobuf messages shared by TCP and HTTP binary write endpoints.

Transport packages must not own log-file creation or storage paths. They receive
configured loggers from process bootstrap.

HTTP routes are versioned by path. Add a separate `registerV2Routes` function
when v2 is introduced; do not branch on the API version inside handlers.

The current TCP wire format is compatibility-sensitive. Protobuf generation and
the custom frame codec must not be consolidated without a protocol migration
plan and client compatibility tests. See
[`TCP_PROTOCOL_MIGRATION.md`](TCP_PROTOCOL_MIGRATION.md).

## Configuration and bootstrap

`pkg/config` owns configuration data only:

- `config.go`: YAML schema, defaults, loading, and validation.
- `http.go`: mapping configuration to HTTP runtime settings.
- `runtime.go`: explicit process-wide logging and cluster initialization.

`internal/bootstrap` maps validated configuration to database options and
composes transport service collections. Only process startup should call the
side-effecting methods in `runtime.go`.

## Storage and domain services

- `pkg/db`: current application-facing database facade.
- `pkg/meta`: durable metadata and indexes.
- `pkg/engine`: WAL, memtable, and hot-write machinery.
- `pkg/sstable`: immutable storage format and readers/writers.
- `pkg/ingest`: file import/export workflows.
- `pkg/query`: reusable query algorithms.
- `pkg/quality`: signal-quality analysis.
- `pkg/coldstorage`: cold-storage backends.

`pkg/db.DB` owns storage resources and implements storage operations without
importing the application package. At the composition root, those operations
are assigned to the narrow interfaces in `application.HTTPServices` and
`application.TCPServices`. Transports receive these explicit service
collections rather than a raw database handle or a compatibility wrapper.

Long-running application operations accept `context.Context`. HTTP handlers
pass the request context, admin jobs pass their cancelable job context, and
cold-storage backends pass it to local copies and AWS SDK calls.

Asynchronous integrity checks and quality scans are owned by
`application.AdminJobService`. The HTTP package only validates requests and
serializes job responses; task state, execution, cancellation, and shutdown
cleanup remain inside the application layer.

PSD channel analysis, epoch time-window conversion, ERP baseline operations,
artifact overlap, and fixed-window quality scoring live in
`internal/application/analysis.go`. HTTP handlers retain only transport
validation, query limits, auditing, and response serialization.

The database package keeps configuration in `options.go`, operational statistics
in `stats.go`, channel catalog helpers in `channel_metadata.go`, WAL recovery
coordination in `recovery.go`, and explicit flush orchestration in `flush.go`.
Study catalog operations live in `study_catalog.go`. `db.go` owns the database
lifecycle and the compact set of core signal reads. EDF import orchestration
lives in `edf_import.go`, and streaming/batch writes live in `signal_write.go`.
Typed queries, event operations, import resume, and compaction in
`extended_operations.go` remain a later split because those sections share more
storage-specific helpers.

## Cross-cutting services

- `pkg/logging`: process logger construction, runtime levels, performance
  metrics, log-file ownership, routing, and rotation.
- `pkg/auth`: authentication and authorization.
- `pkg/audit`: durable audit records.
- `pkg/ipallow`: network allow-list parsing and matching.
- `pkg/domain`: EEG domain models, storage data types, and value conversions.
- `pkg/idgen`: process-wide study identifier generation.
- `pkg/requestctx`: request correlation values carried by `context.Context`.

Avoid adding unrelated shared helpers. Prefer a focused package and keep
dependencies pointing from orchestration toward lower-level mechanisms.

## Tests and generated files

- Unit tests live beside the package they test.
- Black-box HTTP and TCP tests live under `tests/integration`.
- Shared external test harnesses live under `testing`.
- Test inputs live under `testdata`.
- Swagger files under `docs` are generated with `make generate`.

`make build` compiles checked-in generated files and does not modify the source
tree. CI or release preparation should run `make generate` and verify that the
result is committed.
