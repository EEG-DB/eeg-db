# 服务架构 / Server architecture

服务进程管理数据库实例、账户、权限与请求生命周期。每个数据库独立保存 Study、通道、采集事件、质量标记和标注版本。Storage 管理导入状态、信号修订、标注归属、盲标任务和冻结快照。各库共用人员登记 Catalog。Studio 负责读写外部格式、信号处理、分析、盲标操作与分组。

## 访问方式

- TCP 在握手和授权后持有库租约。HTTP 每个请求独立解析目标库并释放租约。进程级账户和日志接口无需选择库。
- `internal/application` 校验类型、查询范围和读取预算。数字值可按通道标定为物理量。缺口以 `spans` 表达。服务端的查重、完整性检查、标注计数和人员交叉检查都用于数据管理。
- Storage 通过 `meta/meta.db` 识别库实例，并在数据目录加锁。同名重建的库具有独立身份。Storage 在冻结时核对每个成员的显式划分、导入状态和标注信号修订，将信号副本与所选已发布标注固定到版本。
- [Storage](https://github.com/EEG-DB/eegdb-storage) 管理 WAL、MemTable、SQLite 和 EDB 段。[Codec](https://github.com/EEG-DB/eegdb-codec) 编解码样本和事件载荷。Studio 本地模式直接使用 Storage，支持本地登记、发布、冻结和恢复。

## 备份范围

`backup DEST` 和 `restore SOURCE` 面向选定的单库，保留原 Catalog 关联。完整科研部署使用 `backup-all DEST` 和 `restore-all SOURCE`。请停服后执行命令，避免两个进程同时持有相同目录。备份时锁定库列表和租约，Storage 按实例顺序阻止写入，生成 Catalog 副本并据此计算人员映射。恢复要求配置中的数据根目录为空，所有库通过校验后才交付。账户、配置、证书与外部冷存储需另行保护和恢复。

```text
Studio ── TLS TCP ─┐
HTTP clients ──────┴─ transport → application → Storage → Codec
                                        └────→ catalog/ + per-store snapshots/
Studio local ────────────────────────────────→ Storage → Codec
```

[调用路径 / Call paths](CODE_CALL_CHAIN.zh-CN.md) · [写入 / Writes](DATA_WRITE_TO_LSM.zh-CN.md)

## English

The process owns database lifetimes, credentials and grants. TCP holds a lease per authorized connection. HTTP acquires and releases one per database request. Application services validate writes, bound reads and expose raw or calibrated values with coverage spans. Integrity checks, duplicate fingerprints, quality counts and subject overlap checks support data management.

Each database owns studies, channels, events, quality marks and annotation revisions. Storage persists import state and signal revision bindings, uses instance IDs to associate people, ownership, blinded tasks and snapshots, and locks each data directory to one owner process. Freezing validates readiness, explicit assignments and annotation signal revisions before pinning signal copies and selected published labels. Storage handles persistence and Codec handles binary payloads. Studio runs import, export, signal analysis, blind review and splitting. Embedded Studio opens Storage directly for local registration and publication.

Run `backup-all DEST` offline for all databases and the shared registry. Run `restore-all SOURCE` against an empty configured data root. A single-store backup retains its original Catalog binding. Keep accounts, TLS, configuration and external cold storage separately. Protect private drafts and identity data.
