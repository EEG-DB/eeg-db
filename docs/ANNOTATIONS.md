# 独立标注集与版本

每条记录可以有多个标注集，名称可以重复。标注保存在服务端 `platform/platform.db`，与采集事件、质量检测、原始采样分别保存。不会改变现有 ERP 的事件或伪迹筛选。备份和迁移时应一并保存平台库和对应数据库的 `platform.id`。

以下路径相对于 `/api/v1/databases/{databaseID}/studies/{studyID}`。需要服务开启平台存储、账户认证，并使用有效的 Bearer 令牌。在数据库内，写入者只能编辑和发布自己的标注集，读取者能看到已发布版本。即使具有管理权限，其他账户也不能读取未发布的私人版本。

| 方法 | 路径 | 请求和响应 |
| --- | --- | --- |
| POST | `/annotation-sets` | 提交 `{"name":"睡眠分期","labels":[{"label":"N2","start_us":0,"end_us":30000000}]}`。返回 201、新 `set_id` 和 `revision=1` |
| GET | `/annotation-sets?set_id=...` | 返回 `versions` 元数据列表。省略 `set_id` 时列出本记录可见的全部版本 |
| GET | `/annotation-sets/{setID}?revision=1` | 读取指定版本及完整 `labels`。省略版本时读取最新可见版本 |
| POST | `/annotation-sets/{setID}/revisions` | 提交 `{"base_revision":1,"labels":[]}`。追加完整快照，返回 201。旧版本保持不变 |
| POST | `/annotation-sets/{setID}/publish` | 提交 `{"revision":2}`。只能发布当前最新草稿。响应包含 `published_at` |

每项必须给出非空 `label` 及相对录制起点的微秒整数 `start_us`、`end_us`。区间为 `[start_us,end_us)`，起止相同表示点。禁止负值和倒置区间。可选 `channel_id` 必须属于记录，省略时表示全局。可选 `confidence` 为 0 到 1，`attributes` 是字符串键值表。未提供 `label_id` 时服务端生成，同版内禁止重复。修订时请保留已有项的 ID，便于比较。空数组表示已检查且没有标注。

版本从 1 开始。发布后可继续追加新草稿，已发布内容不变。固定数据集时记录 `set_id` 与明确的 `revision`，只允许引用已发布版本。并发提交同一基础版本仅一个成功。收到 409 后读取当前版本，确认差异再提交。不可见的标注集返回 404。每次请求体上限 8 MiB。
