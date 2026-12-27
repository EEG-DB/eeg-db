# 备份并演练恢复 / Backup and recovery

先确定恢复目标。要恢复团队中多库共享的人员关系，选择 `backup-all`。只需要还原原 Catalog 下的一个库，可以选择单库备份。两种备份都需要额外保存账户、配置、TLS 材料、外部冷数据和需要留存的审计日志。

## 整套部署 / Deployment

停服，确认其他进程已释放库目录。为备份选择受保护的独立空目录。下面的相对路径从 `eeg-db` 目录计算，使用前确认目标位置和剩余空间。

```bash
./bin/eegdb --config eegdb.yaml database list
./bin/eegdb --config eegdb.yaml backup-all ../lab-backup
```

服务端固定参与备份的库和租约，Storage 协调相关写入并保存 Catalog、库清单和人员映射。记录备份时间与库列表，限制备份访问，私人草稿和身份材料也在保护范围内。

复制配置为 `recovery.yaml`，将 `storage.data_dir` 指向独立的空根目录。检查冷目录和日志路径，避免演练影响原部署。运行以下命令。

```bash
./bin/eegdb --config recovery.yaml restore-all ../lab-backup
./bin/eegdb --config recovery.yaml database list
./bin/eegdb --config recovery.yaml --database default check
```

核对每个库的 `check` 结果，包括 `OK`、缺失、损坏和仅冷端可见的段。恢复配套的账户、TLS 和外部数据后，在隔离环境启动，核对用户授权、跨库归属、已发布标注和一次冻结读窗。确认这些结果前保留原部署。

## 单库 / One database

例如备份 `sleep` 使用 `./bin/eegdb --database sleep backup ../sleep-backup`。恢复时使用 `./bin/eegdb --config recovery.yaml --database sleep restore ../sleep-backup`。目标配置应对应原共享 Catalog，目标库目录须可用于恢复。单库备份无法单独重建整个共享登记。需要恢复为私人副本时，阅读 [Storage 的恢复条件](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/zh-CN/manage/backup-restore.md)。

Stop the service before offline commands. Use an empty, isolated data root for a deployment restore. Verify every database, the shared registry and a frozen read. Restore accounts, TLS, configuration, audit history and external cold data separately.

[CLI](cli.md) · [故障排查 / Troubleshooting](troubleshooting.md) · [文档目录 / Guides](../README.md)
