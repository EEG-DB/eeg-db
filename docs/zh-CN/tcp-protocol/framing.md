# 消息帧与完整性检查

[文档目录](../../../README.md#文档目录) · [TCP Protobuf v1](README.md) · [English](../../en/tcp-protocol/framing.md)

TCP 是字节流。一次读取可能只收到帧头的一部分，也可能有多帧等待读取。按以下顺序解析。

1. 读满 7 字节，前三个字节必须是 ASCII `EDB`。按小端无符号整数解释后四个字节。
2. 拒绝零长度和超过 64 MiB 的消息，再按长度读取序列化的 Envelope 与额外 4 字节校验码。
3. 对原始 7 字节头和消息体计算 CRC32C（Castagnoli）。与尾部小端值相等后才解析消息。
4. 检查 `protocol_version=1`、`request_id` 和预期响应类型。遇到 `ErrorResponse` 按[错误码](errors.md)处理。

[跨语言测试帧](../../../tests/testdata/tcp_protobuf_v1/frames.json) · [Python 读写实现](../../../examples/tcp/python/quickstart.py)
