# TCP 错误与恢复

[文档目录](../../../README.md#文档目录) · [TCP Protobuf v1](README.md) · [English](../../en/tcp-protocol/errors.md)

检查 `ErrorResponse.code`、`message` 和 `retryable`。以下省略 `ERROR_CODE_` 前缀。写入结果不明确时先核对覆盖与已追加事件。

| code | 检查与处理 |
| --- | --- |
| INVALID_FRAME | 核对帧长、字节序、CRC32C |
| INVALID_REQUEST / UNSUPPORTED_MESSAGE | 核对协议版本、消息类型和请求范围 |
| UNAUTHENTICATED / FORBIDDEN | 核对凭证、目标库、授权和任务角色 |
| NOT_FOUND / CONFLICT | 检查可见版本、人员归属和当前导入状态 |
| LIMIT_EXCEEDED | 拆分窗口并减少并发 |
| INTERNAL | 记录请求与连接 ID，关联服务端日志 |

TLS 连接失败时还没有协议响应。先检查地址、端口、允许列表和[证书](../security/tls.md)。
