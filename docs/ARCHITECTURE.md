# EEGDB Architecture

This document describes the current package boundaries. New code must preserve
these dependency directions.

## Entry points

- `cmd/eegdb`: CLI parsing and process startup.
- `cmd/gentestfixtures`: development and test fixture generation.
- `internal/bootstrap`: runtime option mapping and service composition.
- Other `cmd/*` programs are standalone diagnostics or benchmarks.

Command packages should stay thin. Object construction and lifecycle belong in
application bootstrap code rather than transport handlers.

## Transport layer

- `internal/transport/httpapi`: HTTP routing, middleware, request decoding, and response
  encoding. `routes.go` owns API version registration.
- `internal/transport/tcpapi`: TCP listener/session lifecycle and protocol dispatch.
  `protobuf_dispatch.go` maps authenticated frames to handlers.
- `internal/application`: transport-facing use cases and analysis logic. It
  does not import the database package.
- `internal/gen/eegdb/v1`: generated Protobuf messages shared by TCP and HTTP binary write endpoints.

Transport packages must not own log-file creation, database storage paths, or
transfer temporary files. They receive configured loggers and application
services from process bootstrap. `application.FileTransferService` owns unique
upload/export files, cleanup, and resumable-upload retention.

HTTP routes are versioned by path. Add a separate `registerV2Routes` function
when v2 is introduced; do not branch on the API version inside handlers.

The current TCP wire format is defined only by `proto/eegdb/v1/protocol.proto`
and the `EDB | length | Envelope | CRC32C` frame contract. Generated Go/Python
code and golden fixtures must change together.

## Configuration and bootstrap

`pkg/config` owns configuration data only:

- `config.go`: YAML schema, defaults, loading, and validation.
- `http.go`: mapping configuration to HTTP runtime settings.

`internal/bootstrap` maps validated configuration to database options and
composes transport service collections. Its `runtime.go` owns the
process-wide logging and cluster initialization side effects.

`pkg/server` separates the persistent database catalog from the runtime handle
registry. Each Database lives under `databases/<name>` and has an independent
SQLite catalog, WAL, and SSTable tree. HTTP requests, TCP sessions, and
background admin jobs acquire a runtime lease; deletion is rejected while a
lease is active, and Server shutdown waits for leases to drain. Filesystem and
Database open/close I/O run outside the registry mutex.

## Storage and domain services

- `pkg/db`: current application-facing database facade.
- `pkg/meta`: durable metadata and indexes.
- `pkg/engine`: WAL, memtable, and hot-write machinery.
- `pkg/sstable`: immutable storage format and readers/writers.
- `pkg/ingest`: file import/export workflows.
- `pkg/query`: reusable query algorithms.
- `pkg/quality`: signal-quality analysis.
- `pkg/coldstorage`: cold-storage backends.

`pkg/db.Database` owns storage resources and implements storage operations without
importing the application package. Authentication, auditing, paths, and
runtime statistics are exposed through `db.Runtime`, so those process-facing
capabilities do not expand the storage facade. Open failures release every
acquired resource, Close is idempotent and returns aggregated errors, and the
codec's process-wide segment setting is initialized once. Background GC and
compaction share a dedicated worker-lifecycle component.

At the composition root, storage operations and the runtime view are assigned
to the narrow interfaces in `application.HTTPServices` and
`application.TCPServices`. Transports receive these explicit service
collections rather than a raw database handle.

Long-running application operations accept `context.Context`. HTTP handlers
pass the request context, admin jobs pass their cancelable job context, and
cold-storage backends pass it to local copies and AWS SDK calls.

Asynchronous integrity checks and quality scans are owned by
`application.AdminJobService`. The HTTP package only validates requests and
serializes job responses; task state, execution, cancellation, and shutdown
cleanup remain inside the application layer.

Public Study payloads are transport DTOs rather than serialized storage
models. Events have their own endpoints; SSTable paths, remote keys, and local
source paths never appear in Study responses.

Metadata mutations are ownership-oriented and transactional:

- catalog edits update only user-managed Study fields;
- event append/replace operations update only event rows;
- flush/import publication atomically updates SSTable references and high-water
  marks;
- compaction atomically publishes its output, retires inputs, and queues GC;
- deletion follows `active -> deleting -> gc_pending -> removed` and resumes
  after restart.

PSD and quality helpers live in `internal/application/analysis.go`; complete
epoch and ERP use cases live in `analysis_queries.go`. HTTP handlers retain
only transport validation, auditing, error mapping, and response serialization.

The database package keeps configuration in `options.go`, operational statistics
in `runtime.go`, channel catalog helpers in `channel_metadata.go`, WAL recovery
coordination in `recovery.go`, and explicit flush orchestration in `flush.go`.
Study catalog operations live in `study_catalog.go`. `db.go` owns the database
lifecycle and the compact set of core signal reads. EDF import orchestration
lives in `edf_import.go`, and streaming/batch writes live in `signal_write.go`.
Typed queries, events, import resume, compaction, retention, and storage GC have
their own focused files.

## Cross-cutting services

- `pkg/logging`: process logger construction, runtime levels, performance
  metrics, log-file ownership, routing, and rotation.
- `pkg/auth`: authentication and authorization.
- `pkg/audit`: durable audit records.
- `pkg/ipallow`: network allow-list parsing and matching.
- `pkg/domain`: EEG domain models, storage data types, and value conversions.
- `pkg/idgen`: process-wide study identifier generation.
- `pkg/requestctx`: request correlation values carried by `context.Context`.

Database identity is carried through request context and `db.Options`.
Authentication uses the selected Database's token catalog, audit records always
include `database_id`, and Prometheus storage/catalog metrics are emitted for
every persisted Database with a `database_id` label.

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
