# 数据集划分与冻结 / Dataset splits and snapshots

先[核验每条 Study 的人员归属](people.md)。可选用[已发布标注集](annotations.md)的明确版本。每个数据集版本限一个数据库，版本名称在该库同一数据集内唯一。需要读权限才能查看，发布需要写权限。数据库中的读者可以查看该库的所有已发布版本，请在发布前检查通道名、标签和自定义属性中是否有不适合共享的信息。

在 `/api/v1/databases/{databaseID}` 下调用以下接口。

| 方法 / Method | 路径 / Path | 用途 / Purpose |
| --- | --- | --- |
| POST | `/datasets` | 创建并冻结，成功返回 201 和清单 / Freeze and return manifest (201) |
| GET | `/datasets` | 列出 snapshot_id、名称、版本及创建时间 / List snapshot metadata |
| GET | `/datasets/{snapshotID}` | 读取冻结清单 / Read the manifest |
| GET | `/datasets/{snapshotID}/check` | 核对人员归属和集合交叉 / Check assignments and overlap |
| POST | `/windows` | 以 snapshot_id [读取快照中的窗口 / Read frozen windows](windows.md) |

## 发布示例 / Freeze a version

```json
{
  "name": "sleep",
  "version": "v1",
  "seed": 42,
  "weights": [1, 0, 1],
  "members": [
    {"study_id": "s1", "split": "train", "set_id": "published-set-id", "revision": 1},
    {"study_id": "s2", "split": "test"}
  ]
}
```

每个成员必须指定 `train`、`validation` 或 `test`，缺少或非法返回 400，同一人员跨组返回 409。`seed` 和 `weights` 只记录分组参数，调用方提交最终的 `split`。参见[按人分组示例](https://github.com/EEG-DB/.github/blob/main/docs/ai-integration.md)。

- Study ID 重复、权重错误或缺少标注版本返回 400。标注未发布或不属于本条记录返回 404。未关联人员、身份待复核、空记录、原文件摘要或完整信号摘要重复、版本重名及读取期间内容变化返回 409。[查重](duplicates.md)只比较已有文件摘要和规范化后的完整信号，不能检出所有裁切或重采样得到的近似副本。
- 每个成员保留 Study ID、信号摘要、通道定义、各通道结束位置、集合、人员假名、选定标注的版本和标签。冻结前会校验标注版本保存的 `signal_revision` 与当前信号一致，该字段不单独写入成员清单。默认不包含原始事件、质控记录、文件内容或人员主索引。未指定标注集的标签为空数组。
- `check` 返回 clear、unresolved、overlap 和 assignment_changed。管理员合并或撤销人员关联时，原有版本保持不变。再次训练前请检查 clear，若有变化须复核并按需重新发布。
- 发布同步执行，请求体上限 1 MiB。每个数据库一次只发布一个版本，第二个并发发布返回 503。受 HTTP 超时和 `query.max_read_samples` 约束，后者按所有成员的有效样本总量计算，0 表示不限。客户端超时后先列出版本，确认是否已提交。

## 读取错误与快照保护 / Read errors and recovery

冻结只接受 `ready` 记录及与当前信号匹配的已发布标签。只读用户可查看本库全部已发布清单。详见[冻结模型](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/zh-CN/research/datasets.md)和[整库备份](../operations/backup.md)。冻结窗口按请求宽度计费，包含缺口。超限返回 HTTP 413 或 TCP `LIMIT_EXCEEDED`。快照或成员不存在时返回 HTTP 404 或 TCP `NOT_FOUND`。已有快照的清单校验失败、归档丢失或归档标识不符时返回 HTTP 409 或 TCP `CONFLICT`。请保留现场并核对备份，不能用实时数据替换。

## English

Link each study to a verified person. Within a database, readers can inspect all published versions and writers can freeze a unique name/version pair. Review names, labels, signal revision and attributes before sharing. The example uses an optional published annotation revision. Omit the pair to record an empty label array. Freeze rejects importing or failed Studies and rejects labels created against an older signal revision. Storage exposes explicit snapshot deletion and collection of unreferenced archives.

Send an explicit split for each member. Record the returned snapshot ID and recheck identity assignments before training.

Invalid fields return 400. Unavailable published labels return 404. Unresolved people, cross-split identity, duplicate files or signals, empty studies, conflicting versions and concurrent source changes can produce 409. The synchronous request is limited to 1 MiB, HTTP timeouts and `query.max_read_samples` across members. Only one freeze runs per database (503 when busy). After a timeout list versions before retrying.

Use the snapshot ID for repeatable reads. Keep required events and quality records separately. Protect the entire deployment with coordinated backups.

Use a fresh database for Storage schema 8. A missing snapshot or member returns HTTP 404 or TCP `NOT_FOUND`. A damaged manifest or a missing or mismatched archive for an existing snapshot returns HTTP 409 or TCP `CONFLICT`. Read limits include gaps and return HTTP 413 or TCP `LIMIT_EXCEEDED` when exceeded. Freeze also rejects importing or failed Studies and rejects annotation revisions created against an older signal revision.

[HTTP](../API.md) · [TCP](../TCP_PROTOBUF_V1.md#research) · [文档目录 / Guides](../README.md)
