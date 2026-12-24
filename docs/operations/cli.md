# 用命令行管理数据库 / Offline CLI

在运行服务的工作目录执行 `./bin/eegdb --help` 查看命令。以下示例假设配置文件为 `./eegdb.yaml`。命令直接访问本地文件。先停掉使用同一目录的服务，再执行离线管理。在线读取、写入和检查请用 [HTTP](../API.md) 或 [TCP](../TCP_PROTOBUF_V1.md)。

## 准备独立的研究库 / Create a database

```bash
./bin/eegdb database list
./bin/eegdb database create sleep
./bin/eegdb --database sleep check
```

`database list` 查看库名。`database create` 建立新的持久化实例。单库命令依次使用 `--database`、`EEGDB_DATABASE`、`default`。`serve` 与整套部署操作不选择单库。启动服务后，给研究人员[授予该库权限](access.md)。

| 命令参数 / Arguments | 行为 / Behavior |
| --- | --- |
| `[--config FILE] serve` | 启动网络服务，省略子命令也会启动 |
| `user create ADMIN_NAME --password-stdin` | 从标准输入创建管理员。通过受保护的输入提供密码，避免直接写在命令行 |
| `user reset-password USERNAME [--password-stdin]` | 停服后重设密码，可交互输入 |
| `--database sleep query --study ID --channel C3` | 按通道标签查询，打印总数和首尾样本。替换 ID 与标签 |
| `--database sleep check` | 打印完整性结果和有问题的 Study 或文件 |
| `--database sleep backup DEST`、`--database sleep restore SOURCE` | 处理单库，保留原 Catalog 关联 |
| `backup-all DEST`、`restore-all SOURCE` | 处理多库和共享登记，见[备份范围](backup.md) |
| `database delete NAME` | 删除指定库，`default` 受保护。先验证备份及保留要求，同名新库具有新的身份 |

Offline commands open the configured data directory. Stop its owner first. Use the same configuration for inspection and backup. Confirm the selected database and check the restore target separately before destructive operations.

[参数解析 / Source](../../cmd/eegdb/cli.go) · [文档目录 / Guides](../README.md)
