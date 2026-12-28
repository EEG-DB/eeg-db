# 查询信号窗口

[文档目录](../../../README.md#文档目录) · [English](../../en/query-data/README.md)

读波形时选择 `QueryChannelRequest`，完整下载用分页请求。跨记录查询或读取冻结数据时，发送 `WindowsRequest`。

## 批量读取

在 `windows` 中为每个 `SignalWindow` 填入 Study ID 和同频通道。指定 `idx_start/idx_end` 或相对微秒 `start_us/end_us`，两者选一。每次请求 1–256 窗。要固定实验输入，在请求顶层传入 `snapshot_id`。

```protobuf
windows {
  study_id: "A"
  channels: 0
  idx_start: 0
  idx_end: 256
}
```

上例为消息文本表示，传输时使用二进制 Protobuf。按请求顺序读取 `WindowsResponse.windows`。每个通道按 `spans` 将 `samples_le` 的值还原到 `[start_index, start_index + sample_count)`。

[可选 HTTP 窗口示例](../reference/http-windows.md)
- [读取单个通道](channel-query.md)
- [分页下载](batch-read.md)
- [压缩分批读取](compressed-read.md)
