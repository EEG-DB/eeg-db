# 分页传输与一致性

[文档目录](../../../README.md#文档目录) · [TCP Protobuf v1](README.md) · [English](../../en/tcp-protocol/transfer.md)

1. 发送 `GetStudyRequest`，设置 `include_coverage=true`，保存通道区间和响应中的 `transfer_token`。
2. 按通道分别[分页读样本](../query-data/batch-read.md)。同一记录的通道可能有不同采样率，索引不能跨通道照搬。
3. 用 `ReadEventsRequest` 从 `offset=0` 开始，`page_size` 选 1–4096。续页回传响应令牌，按 `next_offset` 继续，零表示结束。
4. 最后用 `include_transfer_token=true` 复查记录。令牌改变时丢弃不一致的副本并重新下载。

需要压缩传输时参考[压缩块读取](../query-data/compressed-read.md)。上传中断时单独[核对覆盖](../write-data/resumable-upload.md)。
