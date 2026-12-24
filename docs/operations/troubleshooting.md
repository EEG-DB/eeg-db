# 先定位请求在哪一步失败 / Troubleshooting

记录时间、协议、库名和请求 ID。HTTP 从 `X-Request-ID` 取值，TCP 同时记录连接 ID。共享诊断信息前去除令牌、密码、人员编号和原始样本。

| 现象 / Symptom | 先检查 / Check | 下一步 / Action |
| --- | --- | --- |
| 启动后库为空 | 工作目录、配置优先级、`storage.data_dir` 和所选库 | 核对原路径与 `database list`，避免在错误目录继续导入 |
| 打开失败 | 目录所有者、权限、元数据版本 | 停止其他持有进程，保留原目录。检查[部署条件](deploy.md) |
| TCP 可用，HTTPS 无法连接 | `http_enabled`、端口、允许地址 | 修改配置后重启，先验证 `/health` |
| 证书校验失败 | 主机名、CA、证书完整性和有效期 | 按 [TLS](../TLS.md) 核对证书，使用受信渠道分发公开 CA |
| HTTP 401 / 403 | 会话、库授权、管理员角色、任务角色 | 重新认证或由管理员检查[权限](access.md) |
| 找不到标注 | Study、结果集 ID、可见修订 | 私人草稿对其他账户不可见，按发布版本读取 |
| HTTP 409 | 基线过期、导入状态、人员归属或归档校验 | 核对具体错误。归档损坏时保留现场，用[备份](backup.md)验证 |
| HTTP 413 / 429 | 负载、样本预算或并发数 | 拆分时间范围、减少并发，按请求 ID 查看慢操作 |
| 数值或长度不符 | 单位、标定、采样率、`spans` | 对照[窗口示例](../api/windows.md)，区分缺口和零值 |

Use request IDs to correlate failures without disclosing credentials or identity data. Start with configuration and directory ownership, then TLS, grants, request limits and data selection. Preserve original files on integrity errors.

[日志与指标 / Logs](observability.md) · [文档目录 / Guides](../README.md)
