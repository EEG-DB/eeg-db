# 服务端文档 / Server documentation

当前实现使用 Storage schema 8。服务端负责账户、库权限、TCP/HTTP 授权和审计。Storage 负责 Study、导入状态、信号修订、人员登记、标注、盲标任务和冻结快照。读写用户可以读取匿名化人员归属，身份变更仍需管理员权限。
[安装与启动 / Installation and startup](../README.md)

- [TCP 帧、会话与传输 / TCP framing, sessions and transfers](TCP_PROTOBUF_V1.md)
- [HTTP 接口与授权 / HTTP API and permissions](API.md)
- [证书与代理部署 / Certificates and proxies](TLS.md)
- [人员登记与身份复核 / Identity review](PEOPLE.md)
- [文件与信号查重 / Duplicate checks](DUPLICATES.md)
- [标注版本、盲标与共识 / Revisions, blinding and consensus](ANNOTATIONS.md)
- [质量标注 / Quality marks](QUALITY.md)
- [数据集冻结 / Frozen datasets](DATASETS.md)
- [批量信号窗口 / Batch signal windows](windows.md)
- [服务架构 / Server architecture](ARCHITECTURE.md)
- [代码调用链 / Call paths](CODE_CALL_CHAIN.zh-CN.md)
- [写入、刷盘与合并 / Writes, flushing and compaction](DATA_WRITE_TO_LSM.zh-CN.md)
- [日志与诊断 / Logs and diagnostics](OBSERVABILITY.zh-CN.md)
- [测试与协议验证 / Testing and protocol checks](TESTING.md)

OpenAPI · [JSON](swagger.json) · [YAML](swagger.yaml)
