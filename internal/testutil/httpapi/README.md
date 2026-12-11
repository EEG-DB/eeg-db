<a id="http-api-test-helpers"></a>

# HTTP API 测试助手 / HTTP API test helpers

该套装包含可重复使用的测试基础设施,而不是测试案例.

This package contains reusable test infrastructure rather than test cases.

- `HTTPHarness`创建了孤立的数据库,审计记录器和HTTP处理器.<br>`HTTPHarness` creates an isolated database, audit logger, and HTTP handler.
- 请求帮助者练习公共的 HTTP 中件堆栈 。<br>Request helpers exercise the public HTTP middleware stack.
- 所有资源均在`testing.TB.Cleanup`注册.<br>All resources are registered with `testing.TB.Cleanup`.

包装是内部的,因为任何生产消费者都不应依赖测试基础设施。

The package is internal because no production consumer should depend on test infrastructure.
