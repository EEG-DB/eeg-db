# 数据集划分与冻结 / Dataset splits and snapshots

先使用[人员登记](PEOPLE.md)关联每条 Study。可选用[已发布标注集](ANNOTATIONS.md)的明确版本。每个数据集版本限一个数据库，版本名称在该库同一数据集内唯一。需要读权限才能查看，发布需要写权限。数据库中的读者可以查看该库的所有已发布版本，请在发布前检查通道名、标签和自定义属性中是否有不适合共享的信息。

在 `/api/v1/databases/{databaseID}` 下调用以下接口。

| 方法 / Method | 路径 / Path | 用途 / Purpose |
| --- | --- | --- |
| POST | `/datasets` | 创建并冻结，成功返回 201 和清单 / Freeze and return manifest (201) |
| GET | `/datasets` | 列出 snapshot_id、名称、版本及创建时间 / List snapshot metadata |
| GET | `/datasets/{snapshotID}` | 读取冻结清单 / Read the manifest |
| GET | `/datasets/{snapshotID}/check` | 核对人员归属和集合交叉 / Check assignments and overlap |
| POST | `/windows` | 以 snapshot_id [读取快照中的窗口 / Read frozen windows](windows.md) |

## 发布示例

```json
{
  "name": "sleep",
  "version": "v1",
  "seed": 42,
  "weights": [80, 10, 10],
  "members": [
    {"study_id": "s1", "split": "train", "set_id": "published-set-id", "revision": 1},
    {"study_id": "s2", "split": "test"}
  ]
}
```

每个成员必须指定 `split`，取值为 `train`、`validation` 或 `test`。缺失或非法返回 400。同一人员跨组返回 409。Studio 的 Python 接口 `Session.freeze` 通过 TCP 查询人员归属，按 `SHA-256(seed/person_id)` 排序，以最大余数法分组，默认权重 80/10/10。服务端仅记录可选的种子与权重。有限人数时小集合可能为空。集合按本次成员重新分配，改变人员范围可能改变已有成员的划分。请在同一版本内训练和评估。清单中的 subject_id 为按库和数据集名称区分的人员假名。

- Study ID 重复、权重错误或缺少标注版本返回 400。标注未发布或不属于本条记录返回 404。未关联人员、身份待复核、空记录、原文件摘要或完整信号摘要重复、版本重名及读取期间内容变化返回 409。[查重](DUPLICATES.md)只比较已有文件摘要和规范化后的完整信号，不能检出所有裁切或重采样得到的近似副本。
- 每个成员保留 Study ID、信号摘要、通道定义、各通道结束位置、集合、人员假名、选定标注的版本和标签。默认不包含原始事件、质控记录、文件内容或人员主索引。未指定标注集的标签为空数组。
- `check` 返回 clear、unresolved、overlap 和 assignment_changed。管理员合并或撤销人员关联时，原有版本保持不变。再次训练前请检查 clear，若有变化须复核并按需重新发布。
- 发布同步执行，请求体上限 1 MiB。服务进程一次只发布一个版本，第二个并发发布返回 503。受 HTTP 超时和 `query.max_read_samples` 约束，后者按所有成员的有效样本总量计算，0 表示不限。客户端超时后先列出版本，确认是否已提交。

## 存储和恢复

首次冻结需要在 `platform/signals` 写入一份无损压缩副本并回读校验。相同库内相同信号的后续版本复用副本。发布后修改或删除原 Study 不会修改快照。未发布的中间数据不对外可见。预留额外空间，制定独立的归档保留策略。API 不提供版本删除。停机备份时连同 `platform/platform.db`、`platform/signals`、各库的 `platform.id` 和服务端其余目录一起备份。

## English

Link each study to a verified person. Within a database, readers can inspect all published versions and writers can freeze a unique name/version pair. Review names, labels and attributes before sharing. The example uses an optional published annotation revision. Omit the pair to record an empty label array.

Every member must specify `train`, `validation` or `test`. Studio’s Python `Session.freeze` uses administrator lookups, orders distinct people by SHA-256 of `seed/person_id` and assigns by largest remainder (80/10/10 by default). Small splits may be empty. Changing the cohort can change assignments. The server validates explicit splits and stores optional seed and weights. Subject pseudonyms are scoped by database and dataset name.

Invalid fields return 400. Unavailable published labels return 404. Unresolved people, cross-split identity, duplicate files or signals, empty studies, conflicting versions and concurrent source changes can produce 409. The synchronous request is limited to 1 MiB, HTTP timeouts and `query.max_read_samples` across members. Only one freeze runs per process (503 when busy). After a timeout list versions before retrying.

A snapshot contains channel definitions, end indices, signal fingerprints, splits, pseudonyms and selected labels. It excludes source files, registry identifiers, events and quality records. Verified lossless signal copies in `platform/signals` can be reused within a database. Live edits and deletion leave the snapshot intact. Use `snapshot_id` for batch reads. Check `clear`, `unresolved`, `overlap` and `assignment_changed` before reuse. Resolve discrepancies and freeze a distinct version when necessary. Budget space for retention. Back up the stopped service, including the platform database, signals and per-database `platform.id` files.
