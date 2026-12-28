# Compressed batches

[Documentation](../../../README.en.md#documentation) · [Query signal windows](README.md) · [简体中文](../../zh-CN/query-data/compressed-read.md)

Send `ReadCompressedBatchRequest` with the [paging fields](batch-read.md), `payload_version=1` and `block_codec`. The server encodes the requested window.

```mermaid
flowchart LR
    Storage --> Window --> Codec --> TCP --> Decoder --> Spans
```

Verify the response version. On nonempty pages decode `compressed_data` with `compression_algorithm`, `data_type` and `sample_count`. Use the actual algorithm ID independently of policy. Measure bytes from the payload. Verify decoded count before placing samples by span.

[Codec decoding guide](https://github.com/EEG-DB/eegdb-codec)
