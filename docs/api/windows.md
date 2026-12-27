# 批量信号窗口 / Batch signal windows

具有数据库读取权限的用户可以将多条记录的窗口放入一个请求。调用 `POST /api/v1/databases/{databaseID}/windows`，请求体使用 JSON。

```json
{
  "snapshot_id": "snapshot-id",
  "windows": [
    {"study_id":"A", "channels":[2,0], "idx_start":512, "idx_end":1024, "physical":true},
    {"study_id":"B", "channels":[1,4,5], "start_us":0, "end_us":1000000}
  ]
}
```

- 省略 `snapshot_id` 时读取当前库。此时各个窗口可能读到并发写入前后的数据。需要复现结果时指定一个冻结快照，所有窗口都从该快照读取。
- 每窗任选一种左闭右开的边界，必须提供起止值。时间是相对录制起点的非负微秒数，两个边界均向上取整至采样点。只接受至少包含一个采样位置的有限范围。窗口可超出实际覆盖范围，缺失区间不会压缩时间轴。
- 一个窗口内的通道需同频。不同窗口之间允许不同的采样率。默认返回原始采样值，`physical: true` 将 INT16/INT24 的数字值按标定转换成物理量。需要重参考时一并请求所有输入通道，在 Studio 按实际采样位置对齐。
- 响应包含原顺序的 `windows`，如指定快照还会返回 `snapshot_id`。每个窗口的 `idx_start`、`idx_end` 是解析后的请求边界，`sample_count` 是实际返回的各通道样本数之和。通道名称 `labels` 与 `channels` 按请求顺序对应。

以下演示另一次单窗请求的响应，该请求只读通道 2 的 `[1,4)`，开启物理量转换，省略快照 ID。索引 2 缺失，索引 3 是真实的零值。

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

`spans` 是该通道实际覆盖的原始样本索引区间。按顺序从紧凑的 `samples` 中取出每段的 `end - start` 个值。完全没有数据时 `samples` 为空数组，`spans` 可省略。数字值的物理单位只描述标定目标，判断是否已标定应检查 `data_type`。

每次调用占用一个查询并发名额，请求体上限为 1 MiB，每批 1–256 窗。服务端在读取波形前按整批累计预算。每窗的索引宽度乘以目标通道数同时计入 `query.max_samples` 和 `query.max_read_samples`。重叠窗口分别计费，缺口不会减少预算。批次超限返回 413，建议拆成更小的请求。无效窗口返回 400，找不到记录或通道返回 404，非有限值无法编码为 JSON 时返回 422，查询繁忙时返回 429。任一窗口失败，整批不返回波形。

## English

Send JSON to `POST /api/v1/databases/{databaseID}/windows` with read access. Omit `snapshot_id` for live data, where concurrent writes may affect windows differently. Supply a snapshot to pin all reads. Each window uses exactly one complete half-open range, either indices or nonnegative relative microseconds. Both time bounds round up to sample indices. Require at least one position and a common rate within each window.

The result preserves window and channel order. `physical: true` calibrates digital INT16/INT24 samples. Check `data_type` for calibration status. Channel `spans` are absolute sample ranges on the original grid. Consume `end - start` values per span from the packed samples. In the response example index 2 is absent and index 3 contains a real zero. Empty channels can omit spans. The window count sums returned samples across channels.

One request uses one concurrency slot and allows 1–256 windows within 1 MiB. Both sample budgets charge requested width times channel count, including gaps and repeated windows. A failing window fails the batch. Handle 400 for invalid ranges, 404 for missing data sources, 413 for excessive budgets, 422 for nonfinite JSON values and 429 for query saturation.


[还原缺口与有效掩码 / Sparse read example](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/zh-CN/query-data/README.md)

[HTTP](../API.md) · [TCP](../TCP_PROTOBUF_V1.md#research) · [文档目录 / Guides](../README.md)
