# 协议黄金帧 / Protocol golden frames

[frames.json](frames.json) 保存确定性 Envelope 和完整 TCP 帧字节。Go 与 Studio 分别比较消息、长度和校验。协议定义见 [protocol.proto](../../../proto/eegdb/v1/protocol.proto)。从服务端根目录运行 `make proto-fixtures` 生成，运行 `make check-python-protocol` 比较两端文件。

## English

The fixture contains deterministic envelope and framed bytes for Go and Studio. Generate it at the server root with `make proto-fixtures` and compare both copies with `make check-python-protocol`. See the [protocol guide](../../../docs/TCP_PROTOBUF_V1.md) for framing and coverage.
