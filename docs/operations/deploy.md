# 从本机到团队部署 / Deploy a shared server

完成[首次启动](../../README.md#快速开始)后，先让一位同机用户连通，再向第二台机器开放。以下数值来自[示例配置](../../config.example.yaml)。已有配置以实际文件为准。

## 目录和进程 / Paths

固定服务工作目录和运行账户。配置文件按 `--config`、`EEGDB_CONFIG`、`./eegdb.yaml` 的顺序选择。为长期运行的服务配置明确的数据根路径，避免更换工作目录后打开另一个空库。

| `storage.data_dir` 下的路径 | 作用 |
| --- | --- |
| `databases/<name>/` | 每个数据库独立持有一个 Storage 目录 |
| `catalog/catalog.db` | 所有库共享的人员登记 |
| `accounts/` | 登录账户及认证相关数据 |
| `tls/` | 自动签发的证书和私钥 |
| `audit.log` | 启用审计后的事件记录 |

Storage 使用元数据版本 8。新部署使用空目录。遇到版本不符时保留原始目录和备份。macOS 和 Linux 上将每个库目录及其 `meta`、`wal`、`sstables` 子目录限定为运行账户访问（`0700`）。权限变化不会升级元数据。

## 允许另一台机器访问 / Connect remotely

1. 保持 `auth.enabled` 开启。在 `server.allowed_ips` 中保留所需回环地址，并加入客户端实际地址。空列表允许所有 IP。只开放需要的端口。
2. Studio 默认使用 TLS TCP 8081。HTTP 集成另开 `server.http_enabled`，HTTPS 端口 8080。示例读写超时均为 30 秒。
3. 使用证书覆盖的地址连接，向远端安全分发公开的 `ca.crt`。自定义证书和代理见 [TLS 部署](../TLS.md)。
4. 重启后用[独立账户](access.md)检查授权库列表和一次小范围读取，核验[访问与审计日志](observability.md)。

## 资源和数据保留 / Resource controls

| 配置组 | 示例设置与影响 |
| --- | --- |
| `query` | `max_samples=1000000`，`max_read_samples=0`，`max_concurrent=16`，HTTP `timeout=30s`。窗口按请求宽度乘通道数计入预算 |
| `storage` | 每个 Study 最多两代内存表，每代容量阈值 64 MiB，周期刷盘 5 分钟。并发导入多条记录时按活跃 Study 数估算内存 |
| `storage` 编码 | 块时长上限 60000 ms，编码分段 1 秒。刷盘、L1 和 L2 分别使用 `lz4`、`zstd`、`smallest`，目标合并文件 256 MiB，周期 1 小时 |
| `gc` | 每小时检查，宽限期 24 小时。`retention_days=0` 关闭按记录年龄删除。设置正值前确认保留策略和备份 |
| `cold_storage` | 默认关闭。启用时使用本地独立目录，`offload_level=2`，单独保护冷数据 |
| `cluster.snowflake_node_id` | 示例值 1。多进程生成 ID 时分配不同的 0–1023 节点号 |
| `logging`、`diagnostics`、`audit` | 慢操作阈值 100 ms，指标开启，pprof 关闭。审计示例按 100 MB 轮转，保留 10 份 |

Pin the working directory, protect the data root and allow only the required clients. Distribute the public CA, verify hostnames and test with a scoped user. Review query budgets, retention and cold data before ingesting a production cohort.

[命令行 / CLI](cli.md) · [恢复演练 / Recovery](backup.md) · [文档目录 / Guides](../README.md)
