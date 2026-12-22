# 服务端调用路径 / Server call paths

从 [main.go](../cmd/eegdb/main.go) 和 [cli.go](../cmd/eegdb/cli.go) 追踪启动。`internal/bootstrap` 将配置转换为 `DBOptions` 和 `ServerOptions`，为 HTTP、TCP 和离线命令组装服务。运行时由 `pkg/server` 管理数据库。

## 请求定位

1. HTTP 从 [路由](../internal/transport/httpapi/routes.go) 进入。`databaseHandler` 解析库名并鉴权，`AcquireHTTP` 提供服务和任务控制器。`defer lease.Release()` 覆盖成功与失败。`platformHandler` 检查科研服务可用性。
2. [TCP](../internal/transport/tcpapi) 从帧解码进入会话，先核对库和授权，再分派 `Envelope.body`。读写使用同一连接的库服务。目录发现不持有库租约。
3. [应用服务](../internal/application) 将请求转换为存储调用。`QuerySignal` 查找通道，按索引或相对时间确定边界，再读样本和覆盖区间。Storage 按服务端预算检查整批窗口并逐段生成信号指纹。
4. [科研服务](../internal/application/services_study.go) 通过 `ReviewScope` 绑定会话操作人与 Study，调用 Storage 的 `Reviews`、`People`、`Freeze` 和 `ReadWindows`。

排查时先通过 `request_id` 定位协议错误，再核对账户授权、库实例、Study ID 和查询预算。读数不符时逐项核对索引、标定与缺口。

## English

Start at the CLI parser and main entrypoint. Bootstrap constructs storage options and protocol-specific service bundles. The server runtime manages database instances.

HTTP routing resolves and authorizes the database, acquires services and an admin job controller, and defers lease release. Research handlers use the same lease. TCP dispatches decoded envelopes against one authorized database session. Catalog discovery takes no lease.

Trace channel reads through `QuerySignal` for metadata, bounds, samples and coverage. Check Storage `internal/db/windows.go` for batch budgets and `duplicates.go` for fingerprints. Research operations bind the actor, database instance, study and channels to annotation access. Use the request ID to distinguish routing, authorization, data selection and calibration failures.
