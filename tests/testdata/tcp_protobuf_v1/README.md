# 协议黄金帧

[English](README.en.md)

客户端接入前，先让自己的编码器生成相同的字节序列。若不一致，分别比较消息体、帧长度和 CRC32C，参见 [TCP 帧定义](../../../docs/zh-CN/reference/tcp-protobuf.md)。

[frames.json](frames.json) 保存确定性 Envelope 和完整 TCP 帧字节。Go 与 Studio 分别比较消息、长度和校验。协议定义见 [protocol.proto](../../../proto/eegdb/v1/protocol.proto)。从服务端根目录运行 `make proto-fixtures` 生成，运行 `make check-python-protocol` 比较两端文件。
