# Query signal windows

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/query-data/README.md)

Use `QueryChannelRequest` for waveform inspection and paged reads for downloads. Send `WindowsRequest` for multiple studies or a frozen snapshot.

## Batch reads

Set a Study ID and same-rate channels for each `SignalWindow` in `windows`. Use either `idx_start/idx_end` or relative microseconds `start_us/end_us`. Send 1–256 windows per request. Supply a top-level `snapshot_id` to pin research inputs.

```protobuf
windows {
  study_id: "A"
  channels: 0
  idx_start: 0
  idx_end: 256
}
```

This example uses text notation. Send binary Protobuf on the wire. Read `WindowsResponse.windows` in request order. For each channel place values from `samples_le` into `[start_index, start_index + sample_count)` for each span.

[Optional HTTP window example](../reference/http-windows.md)
- [Read one channel](channel-query.md)
- [Paged download](batch-read.md)
- [Compressed batches](compressed-read.md)
