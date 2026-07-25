# TCP Protocol Golden Fixtures

`v2_frames.json` is the language-neutral compatibility corpus for the deployed
EEGDB TCP protocol. The Go server and every supported client should consume the
same fixture records.

## Record format

Each JSON array item follows `fixtures.schema.json`:

- `name`: stable fixture identifier;
- `protocol_version`: negotiated protocol version encoded in the envelope;
- `message_type`: numeric value from `docs/TCP_MESSAGE_TYPES.md`;
- `payload_hex`: payload bytes without transport framing;
- `frame_hex`: complete bytes written to the TCP stream.

The complete frame starts with a four-byte **little-endian** envelope length.
The remaining bytes are the protobuf-style envelope used by the current server.

## Regeneration

From the EEGDB repository root:

```shell
go run ./cmd/gentcpfixtures
go test ./pkg/api/tcpapi
git diff -- testdata/tcp_protocol/v2_frames.json
```

Fixture changes must be reviewed as protocol compatibility changes. Refactoring
alone must produce no fixture diff.

## Python client usage

Copy `v2_frames.json` and `fixtures.schema.json` into the Python client's test
data directory, or consume them from a checked-out EEGDB repository. A minimal
frame check is:

```python
import json
import struct

fixtures = json.load(open("v2_frames.json", encoding="utf-8"))
for fixture in fixtures:
    frame = bytes.fromhex(fixture["frame_hex"])
    payload = bytes.fromhex(fixture["payload_hex"])
    envelope_size = struct.unpack("<I", frame[:4])[0]
    assert envelope_size == len(frame) - 4

    decoded = client_protocol.decode_frame(frame)
    assert decoded.message_type == fixture["message_type"]
    assert decoded.payload == payload
    assert client_protocol.encode_frame(decoded.message_type, decoded.payload) == frame
```

The Python test suite should also assert that every locally supported message
type has a fixture. When adding an optional field, old fixtures must continue to
decode; when adding a new message, append a fixture without rewriting existing
records.

## Release gate

A TCP protocol pull request is releasable only when:

1. `make test-protocol` passes in this repository;
2. the fixture generator produces no unexplained diff;
3. the Python client decodes and re-encodes the full corpus;
4. supported protocol version bounds are documented.
