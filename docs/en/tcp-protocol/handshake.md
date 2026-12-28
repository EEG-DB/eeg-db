# Selection and authentication

[Documentation](../../../README.en.md#documentation) · [TCP Protobuf v1](README.md) · [简体中文](../../zh-CN/tcp-protocol/handshake.md)

Use a certified hostname and trusted CA for TLS. Prepare credentials before connecting. The handshake read timeout is five seconds.

| Operation | Envelope.database_id | HandshakeRequest.catalog_only |
| --- | --- | --- |
| Discover authorized databases | Omit | true |
| Open the test database | default | false |

If `auth_required` is true, send credentials or an access token in `AuthRequest`. Discovery returns names in `AuthResponse.databases`, or `HandshakeResponse.databases` without authentication. The discovery connection then closes.

Grants are checked per request. Positive `auth.session_idle_timeout` enables idle expiry. Send `HeartbeatRequest` to maintain activity. I/O timeouts are independent. Finish with `CloseRequest` and close the connection.
