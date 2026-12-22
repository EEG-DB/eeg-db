# 质量标注

数据库保存标注、审核信息和基于标注的计数汇总，信号读取不依据质量等级拒绝或修改样本。

在 `/api/v1/databases/{databaseID}/studies/{studyID}` 下使用以下接口。

| 操作 | 接口 |
| --- | --- |
| 查询标注与汇总 | `GET /quality?channel=0&idx_start=0&idx_end=1024` |
| 新增 | `POST /quality` |
| 更新 | `PATCH /quality/{annotationID}` |
| 删除 | `DELETE /quality/{annotationID}` |

查询可按 `type`、`source`、`severity` 过滤。区间使用左闭右开采样索引，或记录相对微秒 `start` 和 `end`。两种边界不能混用。采样率不一致时，时间查询必须指定通道。

新增标注示例

```json
{"channel_id":0,"start_index":0,"end_index":512,"type":"flatline","severity":"bad","source":"manual"}
```

旧版扫描生成的标注和伪迹事件保留为历史记录。编辑质量标注不会重建或删除采集事件。导入外部标注使用 `source=imported`。Studio 的新检测结果可另存到独立的版本化标注集，通过标注集接口访问。检测、评分和信号剔除均在 Studio 完成。
