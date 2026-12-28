# Duplicate files and signals

[Documentation](../../../README.en.md#documentation) · [Research](README.md) · [简体中文](../../zh-CN/research/duplicates.md)

## TCP Protobuf

Send `DuplicatesRequest` with `study_ids` from a single database and a `mode`. Inspect `file_duplicates` and `signal_duplicates` separately.

[Messages and permissions](../reference/tcp-protobuf.md#research)

## HTTP API

```http
POST /api/v1/databases/default/duplicates/check HTTP/1.1
Authorization: Bearer <access_token>
Content-Type: application/json

{"study_ids":["a","b","c"],"mode":"both"}
```

| Mode | Comparison | Usage |
| --- | --- | --- |
| `file` | Source digest | Compare imports without reading samples. |
| `signal` | Channels, calibration, spans and samples | Match traces across different headers. |
| `both` (default) | Both checks | Check both source and digital signals. |

The read-only request above compares 1–32 distinct study IDs in one database (8 KiB maximum). `file` groups valid declared SHA-256 digests without opening files. `signal` hashes visible samples including unflushed writes. `both` returns both groups. Ordered fingerprints include sample counts. Missing file digests and empty signals are excluded from the respective groups. Matching signals can differ in events and annotations. No records are merged or deleted.

A source change during reading returns 409, unknown studies return 404 and exceeding `query.max_read_samples` returns 413. Smaller requests do not share a snapshot. Compare only matching fingerprint versions.

[Fingerprint specification](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/en/research/duplicates.md) · [Freeze](datasets.md)

[HTTP](../reference/http-api.md) · [TCP](../reference/tcp-protobuf.md#research)
