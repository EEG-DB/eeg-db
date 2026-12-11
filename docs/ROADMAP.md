# EEGDB Roadmap

EEGDB 当前已具备单节点存储、HTTP/Protobuf TCP API、事件与 Trial 查询、Epoch/ERP、PSD、质量分析、保留策略、备份、审计和冷存储能力。以下条目只描述尚未完成的方向。

EEGDB currently provides the single-node storage path, HTTP and Protobuf v1 TCP
APIs, event/trial queries, epoch and ERP analysis, PSD and band power, quality
analysis, retention, backup, audit, and cold storage.

## Near term

<a id="中文说明"></a>

### 中文说明 / Chinese notes

Python 客户端目前已支持 BIDS 目录发现和断点续传上传。近期重点是在有标注的真实数据集上验证伪迹检测阈值，并评估更多数据格式的适配。

The Python client currently supports the continuous uploading of BDS directory discovery and breakpoints. The focus in the near future is to verify the false detection threshold on a genuine, marked data set and assess the suitability of more data formats.

- 校验并调用与标签记录相匹配的Int16文物探测器;在验证其阈值时扩展所支持的样本类型.<br>Validate and tune the int16 artifact detector against labeled recordings; extend supported sample types when their thresholds are validated.

## Later

<a id="中文说明-1"></a>

### 中文说明 / Chinese notes

长期方向包括多节点元数据协调、Study 分片与 SSTable 副本、分布式查询、多租户合规管理和可选 Web UI。GPU 分析只会在真实负载数据证明有收益后评估。

The long-term direction includes multi-nodal metadata coordination, studi segment and SSTable copy, distributed query, multi-tenant compliance management and optional Web UI. GPU analysis can only be assessed after the real load data have proved to be profitable.

- 多节点元数据协调和节点ID分配.<br>Multi-node metadata coordination and node ID allocation.
- 研究层次的硬化,SSTable复制,分布式查询合并.<br>Study-level sharding, SSTable replication, and distributed query merging.
- 多租户管理,合规报告,以及可选的网络UI.<br>Multi-tenant administration, compliance reporting, and an optional web UI.
- 只有在工作量计量后,才评价全球应用单位协助的分析。<br>Evaluate GPU-assisted analysis only after measured workloads justify it.

每项路线图功能完成时，应在同一提交中更新或删除对应条目，避免文档继续宣称已经完成的工作仍未实现。

Every completed feature must update or remove its roadmap entry in the same
commit.
