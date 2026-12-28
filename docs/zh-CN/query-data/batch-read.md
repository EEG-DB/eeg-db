# 分页下载

[文档目录](../../../README.md#文档目录) · [查询信号窗口](README.md) · [English](../../en/query-data/batch-read.md)

先取得[传输令牌](../tcp-protocol/transfer.md)和通道边界。用 `ReadBatchRequest` 设置通道类型、`indexed=true`、`start_index`、每页 `sample_count` 和 `end_index_exclusive`。

按 `spans` 消费紧凑的 `samples_le`。只要 `done=false` 就用 `next_index` 作为下一页起点。缺口可能导致空页，不能用返回点数推进。若未结束且游标不前进，停止并检查响应。
