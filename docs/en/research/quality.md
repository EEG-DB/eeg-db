# Quality annotations

[Documentation](../../../README.en.md#documentation) · [Research](README.md) · [简体中文](../../zh-CN/research/quality.md)

Use paths relative to `/api/v1/databases/{databaseID}/studies/{studyID}`. Read access permits queries. Changes require write access.

| Operation | Endpoint |
| --- | --- |
| List and summarize | `GET /quality?channel=0&idx_start=0&idx_end=1024` |
| Create | `POST /quality` |
| Update | `PATCH /quality/{annotationID}` |
| Delete | `DELETE /quality/{annotationID}` |

```json
{"channel_id":0,"start_index":0,"end_index":512,"type":"flatline","severity":"bad","source":"manual"}
```

Use the study routes above to create, edit, delete or query stored quality marks and counts. Filter by `type`, `source` or `severity`. Specify a half-open sample range or relative microseconds (`start` and `end`). Mixed rates require a channel for time queries. Write `manual` or `imported` marks. The example marks samples 0 through 511 on channel 0.

Quality edits leave acquisition events and samples intact. Studio performs detection, scoring and selection. Saving a Studio report creates a separate [versioned annotation set](annotations.md).

[HTTP](../reference/http-api.md) · [TCP](../reference/tcp-protobuf.md#research)
