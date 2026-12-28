# Go 客户端

[文档目录](../../../README.md#文档目录) · [连接客户端](README.md) · [English](../../en/clients/go.md)

在 `eeg-db` 根目录执行，替换账户名。示例在连接前从终端读取密码。

```bash
go run ./examples/tcp/go -user demo -database default
```

[源码](../../../examples/tcp/go/main.go)使用生成的 Go 消息和仓库内部的帧读写器。独立模块可从协议定义生成绑定并按[帧格式](../tcp-protocol/framing.md)实现收发。Go 的 `internal` 包只能在允许的模块路径下引用。

远端连接用 `-addr host:8081 -ca /path/to/ca.crt` 指定地址和 CA。核对新增的 Study ID 与 `verified: [12, 0, -8, 9]`。
