# TCP Protobuf v1 golden fixtures

`frames.json` is generated from the canonical `proto/eegdb/v1/protocol.proto`
contract and the Go EDB frame writer:

```sh
go run ./cmd/gentcpfixtures
```

Both the Go server and Python client test the exact deterministic Envelope and
frame bytes. The fixture is intentionally replaced, not extended for backward
compatibility, when the unpublished v1 contract changes.
