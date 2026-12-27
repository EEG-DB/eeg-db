# EEGDB Server 使用指南 / Server guides

## 部署和维护 / Run a service

| 目标 / Task | 入口 / Guide |
| --- | --- |
| 启动第一个实例 / Start | [构建与首次连接](../README.md#快速开始) → [部署和配置](operations/deploy.md) → [TLS 与代理](TLS.md) |
| 为团队分配权限 / Grant access | [账户、库权限、会话与操作人](operations/access.md) |
| 管理数据库 / Administer | [命令行与多库管理](operations/cli.md) · [备份与恢复](operations/backup.md) |
| 排查故障 / Diagnose | [常见故障](operations/troubleshooting.md) → [日志、审计和指标](operations/observability.md) |

## 编写客户端 / Build a client

从 [TCP Protobuf v1](TCP_PROTOBUF_V1.md) 的握手和分批传输开始，或用 [HTTP API](API.md) 的 Bash 示例完成创建、写入、读取和退出。HTTP 接口定义可下载 [JSON](swagger.json) 或 [YAML](swagger.yaml)。

| 阶段 / Step | 接口 / Requests |
| --- | --- |
| 传入记录 / Upload | [信号、事件和断点核对](api/signals.md) · [质量标记](api/quality.md) |
| 准备研究 / Prepare | [人员登记和权限](api/people.md) · [查重](api/duplicates.md) |
| 交付结果 / Publish | [标注与盲标](api/annotations.md) → [发布数据集](api/datasets.md) → [批量读窗](api/windows.md) |

## 开发服务端 / Contribute

[请求如何进入 Storage](ARCHITECTURE.md) · [测试与协议生成](TESTING.md) · [Storage 数据模型](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/zh-CN/concepts/data-model.md)

[返回项目 / Server](../README.md)
