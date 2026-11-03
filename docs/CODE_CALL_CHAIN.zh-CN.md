# EEGDB 代码调用链导读

这份文档按“请求从哪里进来、数据怎么落盘、查询怎么读回”的顺序解释 EEGDB。读代码时建议从入口开始，而不是直接跳进某个算法文件。

## 1. 进程启动链条

```text
cmd/eegdb/main.go
  -> parseCLI / config.Load
  -> bootstrap.ApplyLogging / InitCluster
  -> runServers
      -> bootstrap.DBOptions
      -> server.Open
          -> openCatalog: 扫描 databases/<name>
          -> meta.NewAccountStore: 打开全局账户与逐库权限库
          -> 创建或打开 default Database
              -> db.Open
              -> meta.NewStore: 打开 SQLite 元数据和查询索引
              -> engine.NewWAL: 打开写前日志
              -> engine.NewMemTableManager: 准备热写入缓冲
              -> ingest.NewEDFImporter: 准备服务端 EDF 导入器
              -> recoverAllStudies: 从 WAL 恢复未 flush 的热数据
              -> resumeStudyDeletions: 续跑未完成删除
      -> bootstrap.NewDatabaseServiceResolver
      -> httpapi.NewHTTPServer: 注册 HTTP API
      -> tcpapi.NewTCPServer: 注册 TCP 上传/查询协议
      -> 并发启动已启用的监听器；任一异常退出会停止另一个
```

`db.Database` 是存储门面。HTTP 请求和 TCP 会话先从 `server.Server`
获取 Database 租约，再通过 `application.HTTPServices/TCPServices` 调用窄接口。
租约释放前 Database 不会被删除或关闭。

## 2. HTTP 路由链条

```text
httpapi.NewHTTPServer
  -> registerRoutes
      -> /health、/metrics、/swagger
      -> /api/v1/auth/login、/api/v1/admin/users（全局账户）
      -> /api/v1/process/...（管理员进程接口）
      -> /api/v1/databases/{databaseID}/...（数据库作用域）
  -> requestIDMiddleware
  -> loggingMiddleware
  -> ipAllowMiddleware
  -> databaseHandler
      -> DatabaseServiceResolver.AcquireHTTP(databaseID)
      -> 使用全局短期 token，并解析目标 Database 的当前授权
      -> 注入 HTTPServices / AdminJobService
      -> handler
      -> Release database lease
```

`registerRoutes` 是 study 子资源的分发点：

```text
/api/v1/databases/{database}/studies/{id}/events        -> handleReadEventsHTTP / handleWriteEventsHTTP
/api/v1/databases/{database}/studies/{id}/trials        -> handleQueryTrials
/api/v1/databases/{database}/studies/{id}/epochs        -> handleQueryEpochs
/api/v1/databases/{database}/studies/{id}/erp           -> handleQueryERP
/api/v1/databases/{database}/studies/{id}/psd           -> handleQueryMultiPSD
/api/v1/databases/{database}/studies/{id}/quality       -> handleQueryQuality / handleAddQualityAnnotation
/api/v1/databases/{database}/studies/{id}/quality/scan  -> handleQualityScan
/api/v1/databases/{database}/studies/{id}/quality/score -> handleQualityScore
/api/v1/databases/{database}/studies/{id}/quality/scores -> handleQualityScores
/api/v1/databases/{database}/studies/{id}/channels/data -> handleQueryMultiChannel
/api/v1/databases/{database}/studies/{id}/channels/{ch}/arrow -> handleExportChannelArrow
```

新接口统一使用 study 级入口。比如 PSD 单通道也走 `/psd?channels=0`，不再维护旧式 `/channels/{ch}/psd`。

## 3. TCP 上传链条

```text
python_client / 自定义 TCP 客户端
  -> tcpapi.TCPServer.Start
  -> handleProtobufConnection
      -> ProtobufFrameReader 读取并校验 EDB frame
      -> Envelope.handshake_request（选择 database_id 并持有租约）
      -> 可选 Envelope.auth_request（HTTPS 登录签发的短期 token）
      -> ProtobufFrameReader 循环读取 EDB frame
          -> create_study_request -> db.CreateStudy
          -> write_batch_request  -> db.WriteContinuousBatch
          -> write_events_request -> db.AppendEvents
          -> flush_study_request  -> db.FlushMemTable
          -> read_batch_request   -> db.QueryChannelByIndex
          -> read_events_request  -> db.QueryEvents
```

TCP 适合大批量样本，因为它避免了 HTTP multipart/JSON 的额外开销。研究、
通道、采样和事件都使用 `proto/eegdb/v1/protocol.proto` 生成的强类型消息。
协议没有独立 `msg_type` 或手写 JSON payload；类型由 `Envelope.body` oneof 决定。

## 4. 写入落盘链条

实时上传或 TCP 上传的样本先进入热路径：

```text
API/TCP
  -> db.WriteContinuousBatch
  -> engine.MemTableManager
      -> engine.WAL.Append: 先写 WAL，保证进程崩溃可恢复
      -> engine.MemTable: 内存聚合
      -> Flush
          -> sstable.Writer
          -> eegdb-codec/pkg/codec.Encode*
          -> 写 .edb 文件
          -> db.onMemTableFlushed 原子发布 Study 的 SSTable 引用
          -> 清空 MemTable
          -> WAL Sync / Checkpoint
```

导入文件时走冷写路径：

```text
HTTP import EDF
  -> application.FileTransferService（唯一临时文件与清理）
  -> ingest.EDFImporter.Import
      -> 解析 EDF/BDF 头和信号
      -> sstable.Writer
      -> eegdb-codec 编码 chunk
      -> meta.Store 保存 Study / Channel / SSTable 元数据
```

项目现在的方向是：BrainVision、BIDS、EEGLAB、XDF 等格式由 `python_client` 读取并通过 TCP 上传，Go 服务端只保留自身需要的存储、查询、质量和分析能力。

## 5. 查询读取链条

```text
HTTP/TCP query
  -> db.QueryChannelByIndex / QueryChannelsByIndex
      -> 查 Study 元数据，定位覆盖目标 range 的 SSTable
      -> sstable.Reader
      -> eegdb-codec/pkg/codec.Decode*Range
      -> 合并 chunk，裁剪到目标区间
      -> 可选物理值转换 / 重参考 / 降采样
```

`QueryChannelsByIndex` 是多通道分析的基础。Epoch、ERP、PSD 都尽量走这条路径，保证通道对齐和查询限制统一。

## 6. 事件、Trial、Epoch、ERP

事件是 EEGDB 新分析能力的锚点：

```text
AppendEvents
  -> domain.ValidateEvents
  -> meta.Store.AppendEvents（独立事务，不覆盖 Study/SSTable）
  -> QueryEvents 使用 type/code/trial/source/channel/time 过滤
```

MemTable flush、断点续传和 compaction 不再把整条 Study 读出后覆盖：

```text
flush/import -> PublishSSTable / PublishImportProgress
compaction   -> CommitCompaction
delete       -> active -> deleting -> gc_pending -> removed
```

这些操作在 SQLite 事务中只修改自己拥有的字段；删除和 GC 在重启后可恢复。

Trial/ERP 调用链：

```text
handleQueryTrials
  -> application.eventService.QueryTrials
      -> db.Events.QueryTrials
      -> QueryEvents
      -> 按 trial_id 分组 stimulus/response/artifact/marker

handleQueryERP
  -> application.analysisService.QueryERP
      -> QueryEvents 找 stimulus/response 锚点
      -> QueryChannelsByIndex 读取每个 epoch
      -> baseline correction
      -> 聚合 mean/std/sem/count
```

## 7. PSD 与质量检测

PSD：

```text
handleQueryMultiPSD
  -> parsePSDParams
  -> QueryChannelsByIndex
  -> query.WelchPSD
  -> 返回每个 channel 的 freqs/power/bands
```

质量扫描：

```text
handleQualityScan / AdminJobService
  -> quality.DetectorOptions.Normalize
  -> quality.DetectorOptions.Validate
  -> application.qualityService.ScanQuality
    -> db.Quality.ScanQuality
      -> QueryChannelByIndex
      -> quality.DetectInt16Channel
          -> flatline / saturation / spike / line_noise / high_frequency_noise / eye_blink
      -> ReplaceAutoQualityAnnotations
      -> qualityAnnotationsToArtifactEvents
      -> ReplaceEventsBySourceAlgorithm
```

质量扫描会把自动检测出的坏段同步成 `artifact` 事件，使 Epoch/ERP 可以用事件机制做 artifact reject。

## 8. 读代码建议

1. 看 `cmd/eegdb/main.go` 理解进程如何组装。
2. 看 `internal/transport/httpapi/http_server.go` 理解 HTTP 路由。
3. 看 `internal/transport/tcpapi/tcp_server.go`、`protobuf_session.go`、`protobuf_frame.go`、`protobuf_dispatch.go` 和 `protobuf_handlers.go` 理解 TCP 协议。
4. 看 `eegdb-storage/internal/db/db.go` 理解 DB 门面和组件组合。
5. 看 `eegdb-storage/internal/sstable/writer.go` / `reader.go` 理解物理文件。
6. 看 `eegdb-storage/internal/quality/detector.go`、`eegdb-storage/internal/query/psd.go`、`internal/transport/httpapi/handlers_erp.go` 理解分析功能。
