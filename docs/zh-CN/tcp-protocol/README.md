# TCP Protobuf v1

[文档目录](../../../README.md#文档目录) · [English](../../en/tcp-protocol/README.md)

先运行[客户端示例](../clients/README.md)，再用[协议定义](../../../proto/eegdb/v1/protocol.proto)与[消息清单](../reference/tcp-protobuf.md)核对字段。以下按连接、传输、恢复的顺序介绍。

- [消息帧与完整性检查](framing.md)
- [选择库与认证](handshake.md)
- [分页传输与一致性](transfer.md)
- [TCP 错误与恢复](errors.md)

## 按任务查阅

- [样本类型与消息字段](../reference/tcp-protobuf.md)
- [写入与中断恢复](../write-data/README.md)
- [按通道或窗口查询](../query-data/README.md)
- [压缩传输](../query-data/compressed-read.md)