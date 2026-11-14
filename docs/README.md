# Documentation

本目录收录服务端当前实现的接口、架构、协议与运维文档。生成的 OpenAPI 文件保持机器生成格式。

- [Architecture / 架构说明](ARCHITECTURE.md)
- [中文代码调用链](CODE_CALL_CHAIN.zh-CN.md)
- 数据写入与 LSM 落盘流程：[Markdown](DATA_WRITE_TO_LSM.zh-CN.md) · [Word](DATA_WRITE_TO_LSM.zh-CN.docx)
- [TCP Protobuf v1 frame contract / 帧协议](TCP_PROTOBUF_V1.md)
- [TCP upload and download workflow / 上传下载流程](TCP_UPLOAD.md)
- [TCP Envelope field registry / 消息字段表](TCP_MESSAGE_TYPES.md)
- [Quality layer / 质量层](QUALITY.md)
- [日志与可观测性](OBSERVABILITY.zh-CN.md)
- [EDF compression benchmark / 压缩基准](EDF_COMPRESSION_BENCHMARK.md)
- [项目 README](../README.md)
- [HTTP API reference](API.md)
- [Testing guide](TESTING.md)
- [接口测试方法](INTERFACE_TESTING.md)
- [OpenAPI JSON](swagger.json)
- [OpenAPI YAML](swagger.yaml)

历史材料放在 [archive/](archive/README.md)。计划中的工作单列于 [ROADMAP.md](ROADMAP.md)，不作为当前实现说明。
