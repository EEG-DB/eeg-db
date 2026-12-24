# 给一位标注人授权 / Grant access to an annotator

账户属于整个服务，权限按数据库分配。受试者登记描述记录归属，登录账户描述谁在操作。一名研究人员无需成为全局管理员就能查询本库的匿名归属和提交标注。

## 创建和验证 / Provision

1. 在交互启动时创建全局管理员。无人值守环境可用 [CLI](cli.md) 从标准输入接收初始密码。
2. 管理员通过 [HTTP 登录](../API.md)，向 `POST /api/v1/admin/users` 发送 `username`、`password` 和 `is_admin: false`。用户名使用 3–64 个 ASCII 字母、数字、点、下划线或短横线。密码长 12–1024 个 UTF-8 字节，不能全为空白或同一重复字符。
3. 用 `GET /api/v1/admin/users` 确认用户 ID。向 `PUT /api/v1/admin/users/{userID}/permissions/{databaseID}` 提交 `{"permission":"write"}`。只需查阅时授予 `read`。
4. 让新用户单独登录，检查可用库列表，并用一条测试记录验证可见范围。撤销该库权限使用相同路径的 `DELETE`。

| 操作 | 所需权限 | 附加条件 |
| --- | --- | --- |
| 读取样本、查重、读快照、查本人可见标注 | read | 仅限已授权库 |
| 查询单条记录的人员归属 | read | 普通用户只得状态及库内假名，不含候选人和跨库历史 |
| 写入样本、编辑和发布个人标注、冻结 | write | 标注还要核对所有者，冻结需满足数据条件 |
| 盲标提交、复核、发布共识 | write | 还要满足任务角色和阶段 |
| 登记人员、合并、解绑、查历史、管理账户 | 全局管理员 | 需要认证，操作理由避免包含身份明文 |

## 会话与撤销 / Sessions

HTTP 使用 `Authorization: Bearer <access_token>`，结束时调用 `POST /api/v1/auth/logout`。TCP 在握手后认证，后续请求重新检查权限。`auth.session_idle_timeout: 0s` 关闭空闲过期。需要立即终止会话时，管理员可列出 `GET /api/v1/admin/users/{userID}/sessions`，再调用 `DELETE /api/v1/admin/sessions/{sessionID}`。删除用户接口会停用该账户。

Global accounts receive per-database read or write grants. Identity changes require the global administrator. Draft ownership and task roles apply even to authorized users. Keep database and backup files private since local file access bypasses network permissions.

[人员接口 / People](../api/people.md) · [盲标 / Reviews](../api/annotations.md) · [文档目录 / Guides](../README.md)
