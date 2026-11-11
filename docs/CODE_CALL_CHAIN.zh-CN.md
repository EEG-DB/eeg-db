# eeg-db 代码调用链

本文只描述 `eeg-db` 仓库内的进程编排、服务端目录、应用服务、HTTP/TCP 传输、认证和命令行调用链。调用到存储模块的公开接口后即停止，不展开其他仓库的内部实现。

## 1. 代码边界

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

## 2. 进程启动与命令分发

入口在 `cmd/eegdb/main.go`：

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

## 3. 服务端组装与关闭

`cmd/eegdb/serve.go` 的 `runServers` 是常驻进程组合根：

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

## 4. HTTP 请求链

`http_server.go` 创建服务器，`routes.go` 注册 `/api/v1`：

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

## 5. 应用服务组合链

### 单通道与多通道查询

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
      -> 为每个 channel 调用 SignalQueryService.QuerySignal
      -> 对齐结果、单位、采样率和返回范围
```

### Epoch、ERP、PSD 和质量分数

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

## 6. 文件导入与导出

```text
HTTP multipart import
  -> handleImportEDF
  -> FileTransferService.ImportEDF
      -> FileTransferBackend.SaveUpload
      -> ImportBackend.ImportUploadedEDF
      -> 成功后清理临时文件；可恢复失败返回 job 信息

HTTP export
  -> handleExportEDF
  -> FileTransferService.ExportEDF
      -> FileTransferBackend.ExportStudy
      -> ExportArtifact
  -> 流式写 HTTP response
  -> ExportArtifact.Close 清理临时文件
```

临时文件的创建、唯一命名和清理由 `application/file_transfer.go` 与 `bootstrap/file_transfer.go` 负责。

## 7. 后台管理任务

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

## 8. TCP Protobuf 会话链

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
          -> 校验短期 token 和当前数据库权限
      -> dispatchProtobufEnvelope
          -> 检查 read/write 权限
          -> handleProtobuf* 方法
      -> writeProtobufFrame
      -> 会话结束时 Release lease
```

消息到服务：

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

## 9. 认证与逐库授权

```text
login
  -> AccountService.Authenticate
  -> AccountStore 校验密码、token version 和 session
  -> 签发短期 token

数据库作用域请求
  -> 校验 token/session
  -> AccountService.ResolvePermission(databaseID)
  -> 管理员直接通过；普通用户检查当前 read/write grant
```

授权在每次请求时解析，权限不固化在 token 中。持久化调用链位于 `pkg/accountstore`。

## 10. 阅读顺序

1. `cmd/eegdb/main.go`、`cli.go`、`serve.go`
2. `pkg/server/server.go`、`internal/bootstrap/services.go`
3. `internal/application/services.go` 和各用例文件
4. `internal/transport/httpapi/routes.go` 与目标 handler
5. `internal/transport/tcpapi/protobuf_session.go`、`protobuf_dispatch.go`、`protobuf_handlers.go`
6. `pkg/auth`、`pkg/accountstore`、`pkg/logging`
