# HTTP batch windows

[Documentation](../../../README.en.md#documentation) · [Reference](README.md) · [简体中文](../../zh-CN/reference/http-windows.md)

POST the request to `/api/v1/databases/{databaseID}/windows` with a read grant. The response below is a separate example for a sparse interval [1, 4).

```json
{
  "snapshot_id": "snapshot-id",
  "windows": [
    {"study_id":"A", "channels":[2,0], "idx_start":512, "idx_end":1024, "physical":true},
    {"study_id":"B", "channels":[1,4,5], "start_us":0, "end_us":1000000}
  ]
}
```

```json
{
  "windows": [{
    "study_id":"A", "idx_start":1, "idx_end":4, "sample_rate":256,
    "labels":["F3"], "sample_count":2,
    "channels":[{
      "channel_id":2, "data_type":"physical", "unit":"uV", "sample_count":2,
      "spans":[{"start":1,"end":2},{"start":3,"end":4}], "samples":[4.5,0]
    }]
  }]
}
```

Send JSON to `POST /api/v1/databases/{databaseID}/windows` with read access. Omit `snapshot_id` for live data, where concurrent writes may affect windows differently. Supply a snapshot to pin all reads. Each window uses exactly one complete half-open range, either indices or nonnegative relative microseconds. Both time bounds round up to sample indices. Require at least one position and a common rate within each window.

The result preserves window and channel order. `physical: true` calibrates digital INT16/INT24 samples. Check `data_type` for calibration status. Channel `spans` are absolute sample ranges on the original grid. Consume `end - start` values per span from the packed samples. In the response example index 2 is absent and index 3 contains a real zero. Empty channels can omit spans. The window count sums returned samples across channels.

One request uses one concurrency slot and allows 1–256 windows within 1 MiB. Both sample budgets charge requested width times channel count, including gaps and repeated windows. A failing window fails the batch. Handle 400 for invalid ranges, 404 for missing data sources, 413 for excessive budgets, 422 for nonfinite JSON values and 429 for query saturation.

[Sparse read example](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/en/query-data/README.md)

[HTTP](../reference/http-api.md) · [TCP](../reference/tcp-protobuf.md#research)
