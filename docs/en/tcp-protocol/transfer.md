# Paged transfers and consistency

[Documentation](../../../README.en.md#documentation) · [TCP Protobuf v1](README.md) · [简体中文](../../zh-CN/tcp-protocol/transfer.md)

1. Send `GetStudyRequest` with `include_coverage=true`. Save coverage by channel and the returned `transfer_token`.
2. [Page through samples](../query-data/batch-read.md) per channel. Indices differ across sample rates.
3. Start `ReadEventsRequest` at `offset=0` with `page_size` of 1–4096. Echo the token on continuation. Follow `next_offset` until zero.
4. Recheck with `include_transfer_token=true`. Discard the inconsistent copy and restart if the token changed.

See [compressed reads](../query-data/compressed-read.md) for transport encoding. For interrupted uploads [verify coverage](../write-data/resumable-upload.md).
