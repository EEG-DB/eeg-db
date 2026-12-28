# Frame validation

[Documentation](../../../README.en.md#documentation) · [TCP Protobuf v1](README.md) · [简体中文](../../zh-CN/tcp-protocol/framing.md)

TCP is a byte stream. A read can return part of a header or bytes from multiple frames. Parse in this order.

1. Read seven bytes. Verify ASCII `EDB` and interpret the last four bytes as an unsigned little-endian integer.
2. Reject zero and lengths above 64 MiB before reading the serialized Envelope and four checksum bytes.
3. Compute CRC32C (Castagnoli) on the original seven header bytes and body. Compare with the little-endian trailer before parsing.
4. Verify `protocol_version=1`, `request_id` and response type. Handle `ErrorResponse` by [code](errors.md).

[Golden frames](../../../tests/testdata/tcp_protobuf_v1/frames.json) · [Python framing code](../../../examples/tcp/python/quickstart.py)
