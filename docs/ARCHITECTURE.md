# 服务架构 / Server architecture

服务进程管理数据库实例、账户、权限与请求生命周期。每个数据库独立保存 Study、通道、采集事件、质量标记和标注版本。平台库关联跨库身份、标注所有权、盲标任务和冻结快照。Studio 负责读写外部格式、信号处理、分析与分组。

## 访问方式

- TCP 在握手和授权后持有库租约。HTTP 每个请求独立解析目标库并释放租约。进程级账户和日志接口无需选择库。
- `internal/application` 校验类型、查询范围和读取预算。数字值可按通道标定为物理量。缺口以 `spans` 表达。服务端的查重、完整性检查、标注计数和人员交叉检查都用于数据管理。
- `internal/platform` 通过 `platform.id` 识别库实例。同名重建的库具有独立身份。平台在冻结时核对每个成员的显式划分，将信号副本与所选已发布标注固定到版本。
- [Storage](https://github.com/EEG-DB/eegdb-storage) 管理 WAL、MemTable、SQLite 和 EDB 段。[Codec](https://github.com/EEG-DB/eegdb-codec) 编解码样本和事件载荷。Studio 本地模式直接使用 Storage，只具备本地数据能力。

## 备份范围

`backup DEST` 和 `restore SOURCE` 面向选定的单库。要恢复完整平台，停服后保存整个数据目录，包括 `accounts`、`platform/platform.db`、`platform/signals`、`databases`、自动证书和各库 `platform.id`。单独保存配置和外部本地冷存储目录。文件可包含私人标注，限制直接读取权限。

```text
Studio ── TLS TCP ─┐
HTTP clients ──────┴─ transport → application → Storage → Codec
                           └────→ platform → platform.db + signals/
Studio local ────────────────────────────────→ Storage → Codec
```

[调用路径 / Call paths](CODE_CALL_CHAIN.zh-CN.md) · [写入 / Writes](DATA_WRITE_TO_LSM.zh-CN.md)

## English

The process owns database lifetimes, credentials and grants. TCP holds a lease per authorized connection. HTTP acquires and releases one per database request. Application services validate writes, bound reads and expose raw or calibrated values with coverage spans. Integrity checks, duplicate fingerprints, quality counts and subject overlap checks support data management.

Each database owns studies, channels, events, quality marks and annotation revisions. The platform uses instance IDs to associate people, ownership, blinded tasks and snapshots. Freezing validates explicit assignments and pins signal copies and selected published labels. Storage handles persistence and Codec handles binary payloads. Studio runs import, export, signal analysis and splitting. Embedded Studio opens Storage directly without server identity or publication services.

CLI backup and restore target one database. For full recovery stop the service and preserve the data tree, accounts, platform database, frozen signals, database instance IDs, certificates, configuration and any separate local cold directory. Restrict direct file access because it includes private drafts.
