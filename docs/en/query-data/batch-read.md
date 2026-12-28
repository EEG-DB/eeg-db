# Paged download

[Documentation](../../../README.en.md#documentation) · [Query signal windows](README.md) · [简体中文](../../zh-CN/query-data/batch-read.md)

Obtain a [transfer token](../tcp-protocol/transfer.md) and channel bounds. Set the channel type, `indexed=true`, `start_index`, page `sample_count` and `end_index_exclusive` on `ReadBatchRequest`.

Consume compact `samples_le` by span. While `done=false` use `next_index` as the next start. An empty page may cover a gap, so advancing by returned count can stall. Stop and check a nonadvancing cursor.
