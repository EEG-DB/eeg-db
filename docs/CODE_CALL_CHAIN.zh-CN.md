# 服务端调用路径 / Server call paths

从 [main.go](../cmd/eegdb/main.go) 和 [cli.go](../cmd/eegdb/cli.go) 追踪启动。`internal/bootstrap` 将配置转换为 `DBOptions` 和 `ServerOptions`，为 HTTP、TCP 和离线命令组装服务。运行时由 `pkg/server` 管理数据库。

## 请求定位

1. HTTP 从 [路由](../internal/transport/httpapi/routes.go) 进入。`databaseHandler` 解析库名并鉴权，`AcquireHTTP` 提供服务和任务控制器。`defer lease.Release()` 覆盖成功与失败。`platformHandler` 还解析平台实例键。
2. [TCP](../internal/transport/tcpapi) 从帧解码进入会话，先核对库和授权，再分派 `Envelope.body`。读写使用同一连接的库服务。目录发现不持有库租约。
3. [应用服务](../internal/application) 将请求转换为存储调用。`QuerySignal` 查找通道，按索引或相对时间确定边界，再读样本和覆盖区间。`windows.go` 校验整批预算，`duplicates.go` 逐段生成指纹。
4. [平台层](../internal/platform) 管理标注可见性、人员归属和数据集版本。标注路由将操作者、库实例、Study 和通道传入 `AnnotationStore`。`snapshot_source.go` 负责 HTTP 快照数据源。

排查时先通过 `request_id` 定位协议错误，再核对账户授权、库实例、Study ID 和查询预算。读数不符时逐项核对索引、标定与缺口。

## English

Start at the CLI parser and main entrypoint. Bootstrap constructs storage options and protocol-specific service bundles. The server runtime manages database instances.

HTTP routing resolves and authorizes the database, acquires services and an admin job controller, and defers lease release. Platform handlers also resolve the instance key. TCP dispatches decoded envelopes against one authorized database session. Catalog discovery takes no lease.

Trace channel reads through `QuerySignal` for metadata, bounds, samples and coverage. Check `windows.go` for batch budgets and `duplicates.go` for fingerprints. Platform operations bind the actor, database instance, study and channels to annotation access. Use the request ID to distinguish routing, authorization, data selection and calibration failures.
