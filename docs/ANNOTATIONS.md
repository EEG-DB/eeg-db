# 独立标注集与版本

每条记录可以有多个标注集，名称可以重复。标注集、工作标签和不可变版本保存在所属数据库的 `meta/meta.db`，与采集事件、质量检测、原始采样分别保存。不会改变现有 ERP 的事件或伪迹筛选。服务端从 Storage 读取指定版本。冻结数据集时会把该已发布版本的标签复制入快照。

`platform/platform.db` 保存标注集归属、发布记录、盲标提交与审核决定。新建标注集和发布共识时，先写入 Storage，再在平台事务中登记归属和可见性。登记失败会尝试删除新标注集。进程在两次提交间中断可能留下无归属标注集。服务端不会自动公开这些标注集，也不会自动认领本地创建的标注集。

**备份和访问范围**　服务端权限仅约束 API 访问。单库文件和备份包含未发布标注，直接打开文件可读取这些内容。完整备份应停服并保留平台库、账户、各库目录及 `platform.id`。本版使用 Storage 元数据 v3，不提供旧格式迁移。

以下路径相对于 `/api/v1/databases/{databaseID}/studies/{studyID}`。需要服务开启平台存储、账户认证，并使用有效的 Bearer 令牌。在数据库内，写入者只能编辑和发布自己的标注集，读取者能看到已发布版本。即使具有管理权限，其他账户也不能读取未发布的私人版本。

| 方法 | 路径 | 请求和响应 |
| --- | --- | --- |
| POST | `/annotation-sets` | 提交 `{"name":"睡眠分期","labels":[{"label":"N2","start_us":0,"end_us":30000000}]}`。返回 201、新 `set_id` 和 `revision=1` |
| GET | `/annotation-sets?set_id=...` | 返回 `versions` 元数据列表。省略 `set_id` 时列出本记录可见的全部版本 |
| GET | `/annotation-sets/{setID}?revision=1` | 读取指定版本及完整 `labels`。省略版本时读取最新可见版本 |
| POST | `/annotation-sets/{setID}/revisions` | 提交 `{"base_revision":1,"labels":[]}`。追加完整快照，返回 201。旧版本保持不变 |
| POST | `/annotation-sets/{setID}/publish` | 提交 `{"revision":2}`。只能发布当前最新草稿。响应包含 `published_at` |

每项必须给出非空 `label` 及相对录制起点的微秒整数 `start_us`、`end_us`。区间为 `[start_us,end_us)`，起止相同表示点。禁止负值和倒置区间。可选 `channel_id` 必须属于记录，省略时表示全局。可选 `confidence` 为 0 到 1，`attributes` 是字符串键值表。服务端统一通过 `attributes.description` 返回标注备注。未提供 `label_id` 时服务端生成，同版内禁止重复。修订时请保留已有项的 ID，便于比较。空数组表示已检查且没有标注。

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

1. `collecting` 阶段，标注人仅可见自己的提交，复核人可以查看提交进度，尚不能看到具体标签。提交前可自行保存私人草稿。
2. 全员提交后进入 `ready`。复核人可查看所有提交，核对分歧并人工决定最终结果。
3. `reviewed` 表示复核决定已锁定。原始提交、复核理由、共识草案均未对全库公开。
4. `published` 表示共识集已发布。发布和任务绑定在同一事务内完成，可用 `set_id` 和 `revision` 固定到数据集。原始提交仍对其他标注人保密。共识集禁止追加修订，纠错请新建任务。

盲标仅约束当前任务内提交的可见性。库内既有公开标注、采集事件与质量标记仍按各自的接口权限可见。为减少干扰，请在所有盲标任务完成前避免另行发布个人草稿。
