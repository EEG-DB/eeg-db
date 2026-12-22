<a id="服务端文档"></a>

# 服务端文档 / Server documentation

- [人员身份登记与复核](PEOPLE.md) · [文件和信号查重](DUPLICATES.md)
- [独立标注、多人盲标及共识发布](ANNOTATIONS.md)
- [数据集冻结、人员划分和交叉检查](DATASETS.md) · [跨记录批量窗口](windows.md)

- [自动证书、自定义证书与 Nginx / TLS deployment](TLS.md)
- [HTTP API 与账户认证](API.md)，包括账户管理和请求示例。<br>[HTTP API and authentication](API.md), including account management and request examples.
- [TCP Protobuf v1](TCP_PROTOBUF_V1.md)，包括帧格式、上传下载流程、Envelope 字段号和生成步骤。<br>[TCP Protobuf v1](TCP_PROTOBUF_V1.md), including framing, upload/download flows, Envelope field numbers, and code generation.
- [架构与包边界](ARCHITECTURE.md) · [代码调用链](CODE_CALL_CHAIN.zh-CN.md)<br>[Architecture and package boundaries](ARCHITECTURE.md) · [Code call chains](CODE_CALL_CHAIN.zh-CN.md)
- [数据写入与 LSM 落盘](DATA_WRITE_TO_LSM.zh-CN.md)<br>[Write path and LSM persistence](DATA_WRITE_TO_LSM.zh-CN.md)
- [质量标注](QUALITY.md) · [日志与可观测性](OBSERVABILITY.zh-CN.md)<br>[Quality annotations](QUALITY.md) · [Logging and observability](OBSERVABILITY.zh-CN.md)
- [测试指南](TESTING.md)，包括服务端、协议互通与存储绑定的验证入口。<br>[Testing guide](TESTING.md), covering the server, protocol interoperability, and storage bindings.

安装与启动见 [项目 README](../README.md)。生成的 OpenAPI 定义见 [JSON](swagger.json) 和 [YAML](swagger.yaml)。

See the [project README](../README.md) for installation and startup. Generated OpenAPI definitions are available as [JSON](swagger.json) and [YAML](swagger.yaml).
