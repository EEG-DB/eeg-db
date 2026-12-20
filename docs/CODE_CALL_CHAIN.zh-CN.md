<a id="eeg-db-代码调用链"></a>

# eeg-db 代码调用链 / Eeg-db code call chain

本文只描述 `eeg-db` 仓库内的进程编排、服务端目录、应用服务、HTTP/TCP 传输、认证和命令行调用链。调用到存储模块的公开接口后即停止，不展开其他仓库的内部实现。

This document only describes the process organization, service-end directory, application services, HTTP/TCP transmissions, authentication and command line call chains in `eeg-db` repository. It stops when you are called to an open interface of the storage module and does not allow for internal realization in other warehouses.

<a id="1-代码边界"></a>

## 1. 代码边界 / 1. Code boundary

```text
cmd/eegdb                  命令解析和进程生命周期
internal/bootstrap         配置映射、对象组装、数据库服务租约
internal/transport/httpapi HTTP 路由、中间件、参数转换和响应序列化
internal/transport/tcpapi  TCP 会话、Protobuf 帧、认证和消息分发
internal/application       传输无关的用例和组合查询
pkg/server                 多数据库目录、运行时句柄和租约
pkg/accountstore           全局账户、会话和逐库权限持久化
pkg/auth                   认证、token 和授权规则
pkg/config                 配置加载、默认值和校验
pkg/logging / audit        日志、指标和审计
```

`internal/application` 通过窄接口调用存储能力；HTTP/TCP handler 不直接持有底层数据库句柄。

`internal/application` calls storage capacity through a narrow interface; HTTP/TCP handler does not directly hold the bottom database handle.

<a id="2-进程启动与命令分发"></a>

## 2. 进程启动与命令分发 / 2. Process start-up and issuance of orders

入口在 `cmd/eegdb/main.go`：

The entrance is at `cmd/eegdb/main.go`:

```text
main
  -> parseCLI
  -> loadConfig -> config.Load
  -> bootstrap.ApplyLogging
  -> logging.NewManager
  -> bootstrap.InitCluster
  -> commandServe ? runServers : 分发一次性命令
```

一次性命令：

One-time orders:

```text
import   -> withCommandDatabase -> runImport  -> CommandServices.ImportEDF
query    -> withCommandDatabase -> runQuery   -> CommandServices.QueryChannelByIndex
check    -> withCommandDatabase -> runCheck   -> MaintenanceService.CheckWithOptions
backup   -> withCommandDatabase -> runBackup  -> MaintenanceService.CreateBackup
restore  -> databaseRestoreDir  -> storage.RestoreBackup（公开边界）
user     -> withCommandServer   -> AccountAuth.BootstrapAdmin
database -> withCommandServer   -> runDatabaseCLI -> Server Create/List/Delete
```

`main` 只负责进程级资源和退出码，不承载 handler 或数据算法。

`main` is responsible only for process-level resources and exit codes, without carrying handler or data algorithms.

<a id="3-服务端组装与关闭"></a>

## 3. 服务端组装与关闭 / 3. Service-end assembly and closure

`cmd/eegdb/serve.go` 的 `runServers` 是常驻进程组合根：

`runServers` of `cmd/eegdb/serve.go` is the root of a resident process:

```text
runServers
  -> bootstrap.DBOptions / bootstrap.ServerOptions
  -> server.OpenWithOptions
  -> bootstrap.NewDatabaseServiceResolver
  -> 可选 httpapi.NewHTTPServer
  -> 可选 tcpapi.NewTCPServer
  -> 并发 Start
  -> context 取消或任一监听器退出
  -> Stop HTTP/TCP
  -> DatabaseServiceResolver.CloseContext
```

`pkg/server.Server` 管理持久化数据库目录和进程内句柄：

`pkg/server.Server` Manages the contents of the Durable Database Directory and Process:

```text
server.OpenWithOptions
  -> openCatalog
  -> 打开全局 account store
  -> 确保 default 数据库存在

AcquireDatabase(name)
  -> getOrOpen
      -> 已打开：复用 registryEntry
      -> 未打开：reserveOpening -> openDatabaseAt -> finishOpening
  -> 增加 lease 计数
  -> 返回 Lease

Lease.Release -> Server.release
DeleteDatabase -> 拒绝有 lease/opening 的数据库 -> retire -> 清理权限 -> 删除
CloseContext  -> 等待 opening 和 lease 清空 -> 关闭运行时句柄和账户库
```

`bootstrap.DatabaseServiceResolver` 将租约转换成传输层服务：

`bootstrap.DatabaseServiceResolver` converts the lease into a transmission layer service:

```text
AcquireHTTP(databaseID)
  -> Server.AcquireDatabase
  -> bootstrap.HTTPServices
  -> 按数据库复用 AdminJobService
  -> HTTPServiceLease{Services, Jobs, Release}

AcquireTCP(databaseID)
  -> Server.AcquireDatabase
  -> bootstrap.TCPServices
  -> TCPServiceLease{Services, Release}
```

<a id="4-http-请求链"></a>

## 4. HTTP 请求链 / 4. HTTP Request Chain

`http_server.go` 创建服务器，`routes.go` 注册 `/api/v1`：

`http_server.go` Creates a server, `routes.go` Registered `/api/v1`:

```text
HTTP request
  -> requestIDMiddleware
  -> loggingMiddleware
  -> ipAllowMiddleware
  -> authenticate / requireProcessAdmin（按路由）
  -> databaseHandler（数据库作用域路由）
      -> 解析 databaseID
      -> DatabaseServiceResolver.AcquireHTTP
      -> 校验目标数据库的当前权限
      -> 注入 HTTPServices 和 AdminJobService
      -> 具体 handler
      -> lease.Release
  -> writeJSON / writeError
```

主要 handler 到应用服务：

Main handler to app service:

```text
studies CRUD   -> StudyService
channel write  -> SignalWriteService
channel read   -> SignalQueryService / MultiSignalQueryService
events/trials  -> EventService
epochs / ERP   -> AnalysisService
PSD            -> AnalysisService.QueryPSD
quality        -> QualityService / AnalysisService.QueryQualityScores
import/export  -> FileTransferService
check/scan job -> AdminJobService
```

handler 只负责参数、限制、权限、审计、错误映射和响应格式。

Handler is responsible only for parameters, limits, authority, audit, error mapping and response formats.

<a id="5-应用服务组合链"></a>

## 5. 应用服务组合链 / 5. Application of service combination chains

<a id="单通道与多通道查询"></a>

### 单通道与多通道查询 / Single- and multi-channel queries

```text
handleQueryChannel / handleExportChannelArrow
  -> SignalQueryService.QuerySignal
      -> StudyService.GetStudyMetadata
      -> 校验 channel、范围、类型和重参考参数
      -> SignalReadService 查询原生数据
      -> 可选物理值转换 / 重参考 / 降采样
      -> SignalQueryResult

handleQueryMultiChannel
  -> MultiSignalQueryService.QuerySignals
      -> StudyMetadataReader.GetStudyMetadata
      -> 校验通道和查询限制 / Validate channels and query limits
      -> Database.QueryChannelsByIndex (目标与参考通道 / targets and references)
      -> 物理值转换或共享参考均值 / Physical conversion or a shared reference mean
      -> 按请求顺序返回结果 / Return channels in request order
```

HTTP 多通道查询对所有通道使用相同的样本序号区间 `[idx_start, idx_end)`。采样率不同时，同一区间对应的时间长度不同。目标通道和参考通道在一次存储查询中读取。没有匹配样本的目标通道保留类型，返回空数组。重参考仅支持 INT16，逐个目标按与参考通道共有的最短数组长度计算。

HTTP multi-channel reads use the same sample indices `[idx_start, idx_end)` for every channel. The duration varies with the sample rate. One storage query fetches both targets and references. Empty targets retain their type and return an empty array. Re-referencing supports INT16 only and clips each target to the shortest array among that target and its references.

<a id="epocherppsd-和质量分数"></a>

### Epoch、ERP、PSD 和质量分数 / Epoch, ERP, PSD and quality scores

```text
AnalysisService.QueryEpochs
  -> EventService.QueryEvents（选择锚点）
  -> MultiSignalQueryService.QuerySignals（读取各 epoch）
  -> artifact 筛除、baseline correction

AnalysisService.QueryERP
  -> QueryEpochs
  -> 按通道聚合 mean / std / sem / count

AnalysisService.QueryPSD
  -> MultiSignalQueryService.QuerySignals
  -> Welch PSD 与频带汇总

AnalysisService.QueryQualityScores
  -> 解析通道和范围
  -> QualityScoreService.QualityScore
```

这些链在应用层结束于注入的存储接口。

These chains end in the application layer with an injection storage interface.

<a id="6-客户端上传与文件导出"></a>

## 6. 客户端上传与文件导出 / Client upload and export of files

EDF/BDF 等文件由 Python client 解析，经过 TCP CreateStudy、WriteBatch、WriteEvents 和 Flush 进入常规写入链路。服务端接收结构化样本和事件。

EDF/ BDF files are analysed by Python channel, via TCP CreateStudy, WriterBatch, WriterEvents and Flush. The service no longer provides the original file import route.

```text
HTTP export
  -> handleExportEDF
  -> FileTransferService.ExportEDF
      -> FileTransferBackend.ExportStudy
      -> ExportArtifact
  -> 流式写 HTTP response
  -> ExportArtifact.Close 清理临时文件
```

临时文件的创建、唯一命名和清理由 `application/file_transfer.go` 与 `bootstrap/file_transfer.go` 负责。

The creation, sole name and clean-up of temporary files is the responsibility of `application/file_transfer.go` and `bootstrap/file_transfer.go`.

<a id="7-后台管理任务"></a>

## 7. 后台管理任务 / Back-office management tasks

```text
HTTP start job
  -> AdminJobService.StartCheck / StartQualityScan
  -> 创建可取消 context
  -> 受并发上限控制的 worker
  -> databaseAdminOperations
  -> 保存 running/succeeded/failed/canceled 状态

HTTP status/cancel -> AdminJobService.Get / Cancel
```

`DatabaseServiceResolver` 为每个活动数据库维护一个 `AdminJobService`；数据库删除或 resolver 关闭时取消并等待相关任务。

`DatabaseServiceResolver` maintains a `AdminJobService` for each active database; the database is deleted or closed and cancelled while waiting for related tasks.

<a id="8-tcp-protobuf-会话链"></a>

## 8. TCP Protobuf 会话链 / 8. TCP Protobuf session chain

```text
TCPServer.Start
  -> listener.Accept
  -> handleProtobufConnection
      -> protobufSession.run
      -> readProtobufFrame（EDB magic + length + Envelope + CRC32C）
      -> handshake_request
          -> 校验版本和 database_id
          -> DatabaseServiceResolver.AcquireTCP
          -> 会话持有 lease
      -> 可选 auth_request
          -> 校验会话 token 和当前数据库权限
      -> dispatchProtobufEnvelope
          -> 检查 read/write 权限
          -> handleProtobuf* 方法
      -> writeProtobufFrame
      -> 会话结束时 Release lease
```

消息到服务：

Message to service:

```text
study CRUD/search          -> TCPServices 的 StudyService
write_sample / write_batch -> TCPSignalWriteService
read_batch/query_channel   -> SignalReadService / SignalQueryService
read_compressed_batch      -> CompressedSignalReadService
flush_study                -> SignalWriteService.FlushMemTable
write_events/read_events   -> TCPEventService
stats                      -> RuntimeView
```

类型由 `proto/eegdb/v1/protocol.proto` 的 `Envelope.body` oneof 决定。

The type is determined by `Envelope.body` oneof `proto/eegdb/v1/protocol.proto`.

<a id="9-认证与逐库授权"></a>

## 9. 认证与逐库授权 / 9. Certification and per-database authorization

```text
login
  -> AccountService.Login 校验密码
  -> CreateSession 保存空闲截止时间
  -> 签发会话 token

数据库作用域请求
  -> HTTP 校验 token 或 TCP 调用 Session.Revalidate
  -> 校验账户状态、token 版本、会话期限和当前逐库授权
  -> 通过授权后调用 Session.BeginRequest
  -> 完成请求后更新会话空闲截止时间
```

授权在每次请求时解析，权限不固化在 token 中。持久化调用链位于 `pkg/accountstore`。

Allows you to decipher each request, and the permissions are not fixed in token. The lasting call chain is at `pkg/accountstore`.

<a id="10-阅读顺序"></a>

## 10. 阅读顺序 / 10. Reading order

1. `cmd/eegdb/main.go`、`cli.go`、`serve.go`
2. `pkg/server/server.go`、`internal/bootstrap/services.go`
3. `internal/application/services.go` 和各用例文件<br>`internal/application/services.go` and used case files
4. `internal/transport/httpapi/routes.go` 与目标 handler<br>`internal/transport/httpapi/routes.go` and target handler
5. `internal/transport/tcpapi/protobuf_session.go`、`protobuf_dispatch.go`、`protobuf_handlers.go`
6. `pkg/auth`、`pkg/accountstore`、`pkg/logging`
