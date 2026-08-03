# EEGDB Roadmap

EEGDB currently provides the single-node storage path, HTTP and Protobuf v1 TCP
APIs, event/trial queries, epoch and ERP analysis, PSD and band power, quality
analysis, retention, backup, audit, and cold storage.

EEGDB 当前已具备单节点存储、HTTP/Protobuf TCP API、事件与 Trial 查询、Epoch/ERP、PSD、质量分析、保留策略、备份、审计和冷存储能力。以下条目只描述尚未完成的方向。

## Near term

### 中文说明

近期重点是完善实时采样率漂移检测、补齐 Python 侧更多 EEG/BIDS 格式适配和可恢复导入导出，并继续增强基于统一 Event/Quality 模型的伪迹检测。

- Detect declared-versus-observed sample-rate drift during realtime uploads and
  expose warnings through metrics and performance logs.
- Add Python reader adapters for BrainVision, XDF/LSL, EEGLAB, and BIDS EEG;
  EDF/BDF, FIF/MNE, and Curry/CDT uploads are already supported.
- Add resumable BIDS dataset import and selected-study export in the Python
  client. Keep directory parsing outside the Go server.
- Extend artifact detection and quality summaries using the canonical event
  and quality models.

## Later

### 中文说明

长期方向包括多节点元数据协调、Study 分片与 SSTable 副本、分布式查询、多租户合规管理和可选 Web UI。GPU 分析只会在真实负载数据证明有收益后评估。

- Multi-node metadata coordination and node ID allocation.
- Study-level sharding, SSTable replication, and distributed query merging.
- Multi-tenant administration, compliance reporting, and an optional web UI.
- Evaluate GPU-assisted analysis only after measured workloads justify it.

Every completed feature must update or remove its roadmap entry in the same
commit.

每项路线图功能完成时，应在同一提交中更新或删除对应条目，避免文档继续宣称已经完成的工作仍未实现。
