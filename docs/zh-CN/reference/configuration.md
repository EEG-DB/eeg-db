# 配置与限制

[文档目录](../../../README.md#文档目录) · [参考手册](README.md) · [English](../../en/reference/configuration.md)

[示例文件](../../../config.example.yaml)给出完整键名。从现有文件复制到独立测试目录，改动后重启并检查监听地址。

| 键 | 如何判断是否生效 |
| --- | --- |
| server.http_enabled | 开启后用受信 CA 请求 HTTPS /health |
| server.allowed_ips | 同时检查 TCP 与 HTTP。空列表允许所有 IP |
| storage.data_dir | 校对 database list 的输出和备份路径 |
| query.max_samples | 用窗口宽度乘以通道数，汇总后对比预算 |
| query.max_concurrent | 对照请求并发数检查繁忙响应 |

[资源与保留策略](../deploy/README.md) · [诊断](../operations/observability.md)
