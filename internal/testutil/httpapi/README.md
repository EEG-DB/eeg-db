# HTTP 测试工具

[English](README.en.md)

测试请求解析时使用普通实例，验证账户可见性时选认证实例。要验证真实 TLS 连接与端口行为，改用[集成测试](../../../tests/README.md)。

[http.go](http.go) 为测试创建临时数据库和 HTTP 服务，通过 `t.Cleanup` 释放资源。`NewHTTPHarness` 用于基础请求，`NewAuthenticatedHTTPHarness` 用于账户与授权，`NewHTTPHarnessWithAccessLogger` 用于验证访问日志。

`Request` 返回 `httptest.ResponseRecorder`。`PostStudy` 创建记录，`WaitForAdminJob` 等待检查任务。`defaultDatabasePath` 为测试辅助路径补齐默认库，外部请求使用[完整 API 路径](../../../docs/zh-CN/reference/http-api.md)。
