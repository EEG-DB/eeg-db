# TCP and Protobuf Migration Plan

## Current state

The deployed TCP wire format is versioned independently from the HTTP API.
`pkg/api/tcpapi/frame.go` and the message-group `codec_*.go` files currently
define:

- a four-byte little-endian frame length;
- a protobuf-style envelope containing protocol version, message type, and
  payload;
- protocol versions 1 through 2;
- stable message type numbers;
- hand-written payload codecs.

There are currently three overlapping schema sources:

1. `proto/eegdb.proto`, which describes only a subset of messages and points
   `go_package` at a package that is not generated;
2. `pkg/api/pb/message.pb.go`, which is hand-written despite its generated-file
   name;
3. `pkg/api/pb/codec.go` and `pkg/api/tcpapi/codec_*.go`, which implement the
   payloads actually used on the wire.

Until the migration below is complete, the Go codec implementation is the
compatibility source of truth. The incomplete `.proto` file must not be used to
regenerate or replace production codecs.

## Compatibility invariants

Every migration change must preserve these invariants unless the negotiated
protocol version is increased:

- existing message type numbers never change;
- protocol v1 upload clients remain accepted;
- protocol v2 request and response bytes remain readable;
- unknown protobuf fields are ignored;
- the 64 MiB frame limit remains enforced before allocation;
- authentication proof and nonce semantics do not change;
- Go and Python client golden frames continue to round-trip.

Run `make test-protocol` for the server-side protocol gate. Client repositories
must run their own golden-frame suite before a release.
The language-neutral fixture format and Python example are documented in
[`testdata/tcp_protocol/README.md`](../testdata/tcp_protocol/README.md).

## Target structure

```text
proto/eegdb/v2/
  envelope.proto
  handshake.proto
  auth.proto
  study.proto
  signal.proto
  event.proto

internal/gen/eegdb/v2/
  *.pb.go

pkg/api/tcpapi/
  frame.go
  dispatch.go
  compatibility_v1.go
```

Generated files must come only from `protoc` or Buf and must never be edited by
hand. The custom length prefix remains transport framing; generated protobuf
messages own the envelope and payload schemas.

## Migration phases

### Phase 1: freeze the current protocol

Status: complete on the Go server. The generated language-neutral fixtures and
CI compatibility gate are in place; supported clients must consume the same
fixtures as part of their release checks.

1. Add golden byte fixtures for every request and response message.
2. Export the same fixtures to the Python client repository.
3. Record v1 and v2 handshake, authentication, upload, query, event, and error
   flows.
4. Make fixture compatibility a required CI check.

Acceptance: current Go and Python releases read every frozen fixture.

### Phase 2: define complete schemas

1. Create the versioned proto directory shown above.
2. Represent every existing message type without changing field numbers or
   encodings.
3. Correct `go_package` to the generated package.
4. Add Buf configuration and a deterministic `make generate-proto` target.
5. Keep generated code beside the hand-written codec during comparison.

Acceptance: generated messages encode byte-equivalent payloads for all frozen
fixtures.

### Phase 3: dual-codec verification

1. Decode incoming payloads with both implementations in tests.
2. Compare normalized message values.
3. Fuzz both decoders with identical inputs.
4. Verify unknown-field and malformed-frame behavior.

Acceptance: no value or error-class differences across the compatibility
corpus.

### Phase 4: switch the server implementation

1. Replace hand-written payload encoding with generated messages.
2. Retain the current frame prefix and protocol version negotiation.
3. Keep v1 compatibility adapters isolated in `compatibility_v1.go`.
4. Remove `message.pb.go` and the duplicated payload codec only after all
   supported clients have released compatible versions.

Acceptance: server integration tests and all supported client suites pass
against the same server build.

### Phase 5: introduce future protocol versions

Breaking field or semantic changes require a new negotiated protocol version
and a versioned schema package. Adding optional protobuf fields does not require
a new version when older clients can safely ignore them.

## Release rule

Protocol implementation changes must be committed separately from handler,
storage, or logging refactors. A protocol-changing pull request must include:

- the compatibility impact;
- updated golden fixtures;
- Go and Python client test results;
- minimum and maximum supported protocol versions;
- a rollback plan.
