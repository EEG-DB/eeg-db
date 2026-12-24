# 测试目录 / Test layout

修改服务端后先运行相关包测试，再通过完整连接检查客户端看到的结果。

从仓库根目录运行 `make test`。包内测试与实现相邻。`tests/integration/httpapi` 验证路由、账户、读写和管理操作。`tests/integration/tcpapi` 验证握手、会话和 Protobuf 往返。单独执行集成测试使用 `make test-integration`。测试库与输出放入 `t.TempDir()`。

[测试指南 / Guide](../docs/TESTING.md) · [HTTP 测试工具 / Harness](../internal/testutil/httpapi/README.md) · [样本 / Fixtures](testdata/README.md)

## English

Run `make test` from the repository root. Unit tests live next to their packages. Integration suites cover HTTP routing, grants and data operations, plus TCP sessions and message round trips. Use `make test-integration` to isolate them and `t.TempDir()` for test databases.
