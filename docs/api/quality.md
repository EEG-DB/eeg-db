# 质量标注 / Quality annotations

读取标记和汇总需要 `read`，创建、修改与删除需要 `write`。质量等级不会自动过滤样本。[质量标记、采集事件和研究标注](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/zh-CN/concepts/data-model.md)有独立用途。

在 `/api/v1/databases/{databaseID}/studies/{studyID}` 下使用以下接口。

| 操作 / Operation | 接口 / Endpoint |
| --- | --- |
| 查询标注与汇总 / List and summarize | `GET /quality?channel=0&idx_start=0&idx_end=1024` |
| 创建 / Create | `POST /quality` |
| 更新 / Update | `PATCH /quality/{annotationID}` |
| 删除 / Delete | `DELETE /quality/{annotationID}` |

查询可按 `type`、`source`、`severity` 过滤。区间使用左闭右开采样索引，或记录相对微秒 `start` 和 `end`。两种边界不能混用。采样率不一致时，时间查询必须指定通道。

以下请求体在通道 0 标记一段平线。

```json
{"channel_id":0,"start_index":0,"end_index":512,"type":"flatline","severity":"bad","source":"manual"}
```

编辑质量标注不会重建或删除采集事件。导入外部标注使用 `source=imported`。Studio 的检测结果可另存到独立的版本化标注集，通过标注集接口访问。检测、评分和信号剔除均在 Studio 完成。

## English

Use the study routes above to create, edit, delete or query stored quality marks and counts. Filter by `type`, `source` or `severity`. Specify a half-open sample range or relative microseconds (`start` and `end`). Mixed rates require a channel for time queries. Write `manual` or `imported` marks. The example marks samples 0 through 511 on channel 0.

Quality edits leave acquisition events and samples intact. Studio performs detection, scoring and selection. Saving a Studio report creates a separate [versioned annotation set](annotations.md).

[HTTP](../API.md) · [TCP](../TCP_PROTOBUF_V1.md#research) · [文档目录 / Guides](../README.md)
