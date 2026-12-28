# 选择库与认证

[文档目录](../../../README.md#文档目录) · [TCP Protobuf v1](README.md) · [English](../../en/tcp-protocol/handshake.md)

使用证书覆盖的主机名和受信 CA 连接 TLS。连接前准备凭证，握手读取超时为 5 秒。

| 操作 | Envelope.database_id | HandshakeRequest.catalog_only |
| --- | --- | --- |
| 列出有权访问的库 | 省略 | true |
| 打开测试库 | default | false |

若 `auth_required` 为真，发送包含用户名和密码或访问令牌的 `AuthRequest`。列库时从 `AuthResponse.databases` 取结果，免认证时从 `HandshakeResponse.databases` 取。列库连接随后关闭。

正常会话按请求复核权限。正数 `auth.session_idle_timeout` 启用空闲过期，心跳使用 `HeartbeatRequest`。读写超时独立生效。结束时发送 `CloseRequest` 并关闭连接。
