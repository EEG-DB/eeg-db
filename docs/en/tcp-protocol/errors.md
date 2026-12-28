# TCP errors and recovery

[Documentation](../../../README.en.md#documentation) · [TCP Protobuf v1](README.md) · [简体中文](../../zh-CN/tcp-protocol/errors.md)

Inspect `ErrorResponse.code`, `message` and `retryable`. Names omit the `ERROR_CODE_` prefix. Reconcile coverage and appended events before replaying ambiguous writes.

| code | Checks and action |
| --- | --- |
| INVALID_FRAME | Verify length, byte order and CRC32C |
| INVALID_REQUEST / UNSUPPORTED_MESSAGE | Check version, body and bounds |
| UNAUTHENTICATED / FORBIDDEN | Check credentials, database, grants and task role |
| NOT_FOUND / CONFLICT | Check visible revisions, assignments and ingest state |
| LIMIT_EXCEEDED | Split windows and reduce concurrency |
| INTERNAL | Correlate request and connection IDs with server logs |

TLS failures precede protocol responses. Check address, port, allowlist and [certificates](../security/tls.md).
