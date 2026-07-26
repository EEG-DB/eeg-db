# TCP Protobuf v1 migration record

The migration is complete. EEGDB intentionally replaced the unpublished legacy
TCP formats without a compatibility adapter.

## Current contract

- Canonical schema: `proto/eegdb/v1/protocol.proto`
- Go binding: `internal/gen/eegdb/v1/protocol.pb.go`
- Python binding source: `gen/python/eegdb/v1/protocol_pb2.py`
- Frame: `EDB | uint32-le length | Envelope | uint32-le CRC32C`
- Protocol version: `1`
- Maximum serialized Envelope: 64 MiB

`pkg/api/tcpapi` uses generated oneof request and response types throughout.
The old message-number dispatch, hand-written payload codecs, JSON event
frames, and v1/v2 compatibility paths have been removed.

## Recovery rule

After authentication, bad Magic, Length, CRC32C, or Protobuf bytes produce an
error response and frame resynchronization. They do not close the connection.
Authentication failure, client disconnect, fatal socket errors, explicit
client close, and server shutdown may end a connection.

## Generation and compatibility gates

```sh
make proto-lint
make proto-generate
go run ./cmd/gentcpfixtures
make sync-python-protocol
go test ./pkg/api/tcpapi
```

`testdata/tcp_protobuf_v1/frames.json` contains deterministic Envelope and full
frame bytes. EEGDB and `eegdb_client_py` both validate it. CI also checks that
the vendored Python binding and fixture are byte-identical to EEGDB's generated
outputs.

`make check-python-protocol` performs the same cross-repository comparison
without writing files and is suitable for CI.

## Dependency boundary

`eegdb-codec` owns compression algorithms and stable codec IDs; it does not own
transport schemas or code generation. EEGDB maps Protobuf `BlockCodec` values
`1..5` to codec IDs `0..4`, with `UNSPECIFIED` selecting `Best`.

Any future incompatible wire change must use a new versioned schema package
such as `eegdb.v2`; v1 files must not be silently repurposed after release.
