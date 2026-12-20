<a id="tcp-protobuf-v1-golden-fixtures"></a>

# TCP Protobuf v1 黄金测试数据 / TCP Protobuf v1 golden fixtures

`frames.json` 由 Cononical 生成 `proto/eegdb/v1/protocol.proto` 合同和 Go EDB 帧写入器:

`frames.json` is generated from the canonical `proto/eegdb/v1/protocol.proto` contract and the Go EDB frame writer:

```sh
go run ./tests/gentcpfixtures
```

Go 服务器和 Python 客户端都测试精确的决定性信封和帧字节。 当未发布的 v1 合同更改时, 重新生成固定字节 。

Both the Go server and Python client test the exact deterministic Envelope and frame bytes. Regenerate the fixture whenever the unpublished v1 contract changes.
