# 标注版本与盲标

[文档目录](../../../README.md#文档目录) · [科研协作](README.md) · [English](../../en/research/annotations.md)

## TCP Protobuf

使用 `AnnotationRequest` 的 `CREATE → REVISE → PUBLISH` 保存并发布个人版本。盲标流程为 `CREATE_TASK → SUBMIT → REVIEW → PUBLISH_CONSENSUS`，每人使用自己的认证会话。

[消息与权限](../reference/tcp-protobuf.md#research)

## HTTP API

使用写权限创建个人标注集，或发起至少两名其他写入者参加的盲标任务。保存成功后记录 `set_id` 与 `revision`，发布指定版本后即可在[冻结请求](datasets.md)中引用。标注与信号修订的关系见 [Storage 标注模型](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/zh-CN/research/annotations.md)。直接读取目录和备份可见私人草稿，请限制文件访问。

## 创建和发布个人标注

以下路径相对于 `/api/v1/databases/{databaseID}/studies/{studyID}`。需要服务开启账户认证，并使用有效的 Bearer 令牌。在数据库内，写入者只能编辑和发布自己的标注集，读取者能看到已发布版本。即使具有管理权限，其他账户也不能读取未发布的私人版本。

| 方法 | 路径 | 请求和响应 |
| --- | --- | --- |
| POST | `/annotation-sets` | 提交 `{"name":"睡眠分期","labels":[{"label":"N2","start_us":0,"end_us":30000000}]}`。返回 201、新 `set_id` 和 `revision=1` |
| GET | `/annotation-sets?set_id=...` | 返回 `versions` 元数据列表。省略 `set_id` 时列出本记录可见的全部版本 |
| GET | `/annotation-sets/{setID}?revision=1` | 读取指定版本及完整 `labels`。省略版本时读取最新可见版本 |
| POST | `/annotation-sets/{setID}/revisions` | 提交 `{"base_revision":1,"labels":[]}`。追加完整快照，返回 201。已保存版本不可变 |
| POST | `/annotation-sets/{setID}/publish` | 提交 `{"revision":2}`。只能发布当前最新草稿。响应包含 `published_at` |

每项必须给出非空 `label` 及相对录制起点的微秒整数 `start_us`、`end_us`。区间为 `[start_us,end_us)`，起止相同表示点。禁止负值和倒置区间。标注可以是全局的，也可指定记录内的 `channel_id`、`channel_ids` 或 `derivations`，三种目标互斥。可选 `confidence` 为 0 到 1，`attributes` 是字符串键值表。服务端统一通过 `attributes.description` 返回标注备注。未提供 `label_id` 时服务端生成，同版内禁止重复。修订时请保留已有项的 ID，便于比较。空数组表示已检查且没有标注。

HTTP 和 TCP 创建标注集时均可在 `name` 和 `labels` 之外指定 `layer`，定义范围、时间模式和标签。用 `definition_id` 和 `time_kind` 关联具体规则，`derivations` 保留导联方案版本、输入通道和权重。

版本从 1 开始。发布后可继续追加新草稿，已发布内容不变。固定数据集时记录 `set_id` 与明确的 `revision`，只允许引用已发布版本。并发提交同一基础版本仅一个成功。收到 409 后读取当前版本，确认差异再提交。不可见的标注集返回 404。每次请求体上限 8 MiB。

## 多人盲标和复核

发起人负责复核。请为每个标注人使用独立账户。创建任务时，服务验证标注人具有当前数据库写权限，至少两人且与复核人不同。提交时仍需具备写权限。任务列表仅显示自己参与的任务。

| 方法 | 路径 | 入参或返回 |
| --- | --- | --- |
| POST | `/annotation-tasks` | `{"name":"第一次盲标","annotators":["ann-one","ann-two"]}`，返回 `task_id` |
| GET | `/annotation-tasks` | `tasks` 列出可见任务概要和状态 |
| GET | `/annotation-tasks/{taskID}` | 返回任务详情、当前账号可见的 `submissions` 和已发布的共识版本引用 |
| POST | `/annotation-tasks/{taskID}/submit` | `{"labels":[]}` 或非空标注数组，每人仅提交一次 |
| POST | `/annotation-tasks/{taskID}/review` | 由复核人提交 `{"note":"对照两份标注，未发现符合条件的区间","labels":[]}`。须提供理由和完整共识标注 |
| POST | `/annotation-tasks/{taskID}/publish` | 无需请求体。返回仅含共识标签的已发布版本，`revision` 固定为 1 |

按 `collecting` → `ready` → `reviewed` → `published` 检查任务进度。公布共识后，其他标注人仍无权读取彼此的原始提交。已有公开标签和事件仍可见。完整的[状态与可见性规则](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/zh-CN/research/reviews.md)由 Storage 维护。

[HTTP](../reference/http-api.md) · [TCP](../reference/tcp-protobuf.md#research)
