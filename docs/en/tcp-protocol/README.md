# TCP Protobuf v1

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/tcp-protocol/README.md)

Run the [clients](../clients/README.md), then compare the [schema](../../../proto/eegdb/v1/protocol.proto) with the [message catalog](../reference/tcp-protobuf.md). Follow the connection, transfer and recovery steps below.

- [Frame validation](framing.md)
- [Selection and authentication](handshake.md)
- [Paged transfers and consistency](transfer.md)
- [TCP errors and recovery](errors.md)

## By task

- [Sample types and message fields](../reference/tcp-protobuf.md)
- [Write and resume](../write-data/README.md)
- [Channel and window queries](../query-data/README.md)
- [Compressed transfer](../query-data/compressed-read.md)