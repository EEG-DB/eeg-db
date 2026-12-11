# EEGDB Architecture / EEGDB 架构

本文描述当前的包边界。新增代码必须保持这些依赖方向。

This document describes the current package boundaries. New code must preserve these dependency directions.

## Entry points / 程序入口

- `cmd/eegdb`：CLI 参数解析和进程启动。<br>`cmd/eegdb`: CLI parsing and process startup.
- `cmd/gentestfixtures`：生成开发和测试 fixture。<br>`cmd/gentestfixtures`: development and test fixture generation.
- `internal/bootstrap`：把配置映射为运行时选项并组装服务。<br>`internal/bootstrap`: runtime option mapping and service composition.
- 其他 `cmd/*` 程序是独立的诊断或基准测试工具。<br>Other `cmd/*` programs are standalone diagnostics or benchmarks.

命令包应保持轻量。对象创建和生命周期管理属于应用 bootstrap 代码，不应放在传输层 handler 中。

Command packages should stay thin. Object construction and lifecycle belong in application bootstrap code rather than transport handlers.

## Transport layer / 传输层

- `internal/transport/httpapi`：负责 HTTP 路由、中间件、请求解码和响应编码；API 版本路由统一在 `routes.go` 注册。<br>`internal/transport/httpapi`: HTTP routing, middleware, request decoding, and response encoding. `routes.go` owns API version registration.
- `internal/transport/tcpapi`：负责 TCP 监听器、会话生命周期和协议分发；`protobuf_dispatch.go` 把已认证的帧映射到对应 handler。<br>`internal/transport/tcpapi`: TCP listener/session lifecycle and protocol dispatch. `protobuf_dispatch.go` maps authenticated frames to handlers.
- `internal/application`：定义传输层使用的用例和分析逻辑，不导入数据库实现包。<br>`internal/application`: transport-facing use cases and analysis logic. It does not import the database package.
- `internal/gen/eegdb/v1`：TCP 协议使用的 Protobuf 生成代码。<br>`internal/gen/eegdb/v1`: generated Protobuf messages used by the TCP protocol.

传输包不能负责创建日志文件、决定数据库存储路径或管理传输临时文件。它们从进程 bootstrap 接收配置好的 logger 和应用服务。唯一上传/导出文件、清理和断点续传文件保留策略由 `application.FileTransferService` 负责。

Transport packages must not own log-file creation, database storage paths, or transfer temporary files. They receive configured loggers and application services from process bootstrap. `application.FileTransferService` owns unique upload/export files, cleanup, and resumable-upload retention.

HTTP 路由统一使用 `/api/v1` 路径和单一当前实现。

HTTP routes use the `/api/v1` path and a single current implementation.

当前 TCP 线协议只由 `proto/eegdb/v1/protocol.proto` 和 `EDB | length | Envelope | CRC32C` 帧约定定义。Go/Python 生成代码和 golden fixture 必须同步修改。

The current TCP wire format is defined only by `proto/eegdb/v1/protocol.proto` and the `EDB | length | Envelope | CRC32C` frame contract. Generated Go/Python code and golden fixtures must change together.

## Configuration and bootstrap / 配置与启动组装

`pkg/config` 只负责配置数据：

`pkg/config` owns configuration data only:

- `config.go`：YAML schema、默认值、加载和校验。<br>`config.go`: YAML schema, defaults, loading, and validation.
- `http.go`：把配置映射为 HTTP 运行时设置。<br>`http.go`: mapping configuration to HTTP runtime settings.
- `tcp.go`：把配置映射为 TCP 运行时设置。<br>`tcp.go`: mapping configuration to TCP runtime settings.

`internal/bootstrap` 把校验后的配置转换为数据库选项，并组装传输层使用的服务集合。其中 `runtime.go` 负责进程级日志和集群初始化等有副作用的操作。

`internal/bootstrap` maps validated configuration to database options and composes transport service collections. Its `runtime.go` owns the process-wide logging and cluster initialization side effects.

`pkg/server` 将持久化数据库目录与运行时句柄注册表分离。每个 Database 位于 `databases/<name>` 下，并拥有独立的 SQLite catalog、WAL 和 SSTable 树。HTTP 请求、TCP 会话和后台管理任务都要获取运行时租约；存在有效租约时拒绝删除数据库，Server 关闭时会等待租约全部释放。文件系统操作和 Database 打开/关闭 I/O 在注册表互斥锁之外执行。

`pkg/server` separates the persistent database catalog from the runtime handle registry. Each Database lives under `databases/<name>` and has an independent SQLite catalog, WAL, and SSTable tree. HTTP requests, TCP sessions, and background admin jobs acquire a runtime lease; deletion is rejected while a lease is active, and Server shutdown waits for leases to drain. Filesystem and Database open/close I/O run outside the registry mutex.

全局账户、逐库权限、token 版本、可独立撤销的登录会话及签名密钥只在仅属主可访问的 `<data_dir>/accounts` 存放一份，与数据库元数据分离。管理员绕过逐库授权；普通用户必须拥有目标数据库的 read 或 write 权限。系统在查找数据库前及每次请求时解析授权，不把权限固化进 token。密码与管理员角色变化递增账户 token 版本，签名密钥轮换使全部 token 失效。

Global accounts, per-database permissions, token versions, independently revocable sessions, and the signing key are stored once under the owner-only `<data_dir>/accounts`, independently of database metadata. Administrators bypass database grants; ordinary users need a read or write grant for the selected database. Grants are resolved before database lookup and on every request rather than embedded in access tokens. Password and administrator-role changes increment the account token version; signing-key rotation invalidates every token.

## Storage and domain services / 存储与领域服务

Storage 由独立的
[`eegdb-storage`](https://github.com/eegdb/eegdb-storage) 仓库维护。EEGDB
依赖其版本化 module，本仓库不再保留 storage 源码副本。

Storage is maintained in the independent
[`eegdb-storage`](https://github.com/eegdb/eegdb-storage) repository. EEGDB
consumes a versioned module and does not keep a source copy in this repository.

- `eegdb-storage` 模块根：面向嵌入式使用的 `Store` API，以及 EEGDB 服务端集成使用的类型别名。<br>`eegdb-storage` module root: supported embedded `Store` API and the aliases used by EEGDB's server integration.
- `eegdb-storage/internal/db`：模块根门面背后的存储实现。<br>`eegdb-storage/internal/db`: storage implementation behind that module-root facade.
- `eegdb-storage/internal/storage`：连接公共领域元数据与物理文件状态的数据库内部记录，避免在 API payload 中暴露存储路径。<br>`eegdb-storage/internal/storage`: database-internal records that connect public domain metadata to physical file state without exposing storage paths in API payloads.
- `eegdb-storage/internal/meta`：持久化元数据和索引。<br>`eegdb-storage/internal/meta`: durable metadata and indexes.
- `eegdb-storage/internal/engine`：WAL、MemTable 和热写入机制。<br>`eegdb-storage/internal/engine`: WAL, memtable, and hot-write machinery.
- `eegdb-storage/internal/sstable`：不可变存储格式及其 reader/writer。<br>`eegdb-storage/internal/sstable`: immutable storage format and readers/writers.
- `eegdb-storage/internal/ingest`：文件导入和导出流程。<br>`eegdb-storage/internal/ingest`: file import/export workflows.
- `eegdb-storage/internal/query`：可复用查询算法。<br>`eegdb-storage/internal/query`: reusable query algorithms.
- `eegdb-storage/internal/quality`：信号质量分析。<br>`eegdb-storage/internal/quality`: signal-quality analysis.
- `eegdb-storage/internal/coldstorage`：冷存储后端。<br>`eegdb-storage/internal/coldstorage`: cold-storage backends.

存储 `Database` 持有存储资源并实现存储操作，但不导入 application 包。认证选项属于 EEGDB 的 `server.ServerOptions`；存储选项只配置持久化和存储操作审计。模块根公开嵌入式 `Store` API 及服务端集成所需类型，实现包位于 Go `internal/` 边界内，只能由 storage 模块自身导入。打开失败时会释放所有已获取资源；Close 可重复调用并返回聚合错误；codec 的进程级分段设置只初始化一次。后台 GC 和 compaction 共用专门的 worker 生命周期组件。

The storage `Database` owns storage resources and implements storage operations without importing the application package. Authentication options live in EEGDB's `server.ServerOptions`; the storage options only configure persistence and storage-operation auditing. The module root exposes the embeddable `Store` API and the types needed by server integration, and implementation packages under Go's `internal/` directory are importable only within the storage module. Open failures release every acquired resource, Close is idempotent and returns aggregated errors, and the codec's process-wide segment setting is initialized once. Background GC and compaction share a dedicated worker-lifecycle component.

在对象组装根中，存储操作和运行时视图会被绑定到 `application.HTTPServices`、`application.TCPServices` 的窄接口。传输层接收这些明确的服务集合，而不是原始数据库句柄。

At the composition root, storage operations and the runtime view are assigned to the narrow interfaces in `application.HTTPServices` and `application.TCPServices`. Transports receive these explicit service collections rather than a raw database handle.

长时间运行的应用操作接收 `context.Context`。HTTP handler 传递请求 context，管理任务传递可取消的任务 context，冷存储后端则把 context 继续传给本地复制和 AWS SDK 调用。

Long-running application operations accept `context.Context`. HTTP handlers pass the request context, admin jobs pass their cancelable job context, and cold-storage backends pass it to local copies and AWS SDK calls.

异步完整性检查和质量扫描由 `application.AdminJobService` 管理。HTTP 包只校验请求并序列化任务响应；任务状态、执行、取消和关闭清理由应用层负责。

Asynchronous integrity checks and quality scans are owned by `application.AdminJobService`. The HTTP package only validates requests and serializes job responses; task state, execution, cancellation, and shutdown cleanup remain inside the application layer.

公开的 Study payload 是传输 DTO，不是存储模型的直接序列化。Event 使用独立接口；SSTable 路径、远端 key 和本地源文件路径不会出现在 Study 响应中。

Public Study payloads are transport DTOs rather than serialized storage models. Events have their own endpoints; SSTable paths, remote keys, and local source paths never appear in Study responses.

元数据变异是面向所有权和交易的:

Metadata mutations are ownership-oriented and transactional:

- 目录编辑仅更新用户管理的研究字段;<br>catalog edits update only user-managed Study fields;
- 事件附加/替换操作仅更新事件行;<br>event append/replace operations update only event rows;
- a. 冲洗/进口出版物在解剖学上更新了SSTable参考文献和高水分;<br>flush/import publication atomically updates SSTable references and high-water marks;
- 压缩原子公布其输出,退出输入,并排队GC;<br>compaction atomically publishes its output, retires inputs, and queues GC;
- 删除遵循 `active -> deleting -> gc_pending -> removed` 状态机，并可在重启后继续。<br>deletion follows `active -> deleting -> gc_pending -> removed` and resumes after restart.

元数据修改按照字段所有权划分，并使用事务保证一致性：

Metadata modifications are divided by field ownership and use to ensure consistency:

- catalog 编辑只更新由用户管理的 Study 字段；<br>Catalog edits only to update a user-managed Study field;
- Event 追加和替换只更新事件记录；<br>Event add and replace only updates the event record;
- flush/import 发布会原子更新 SSTable 引用和写入高水位；<br>Flush/import release atom update STtable quotes and writes to high water levels;
- compaction 原子发布输出、停用输入并加入 GC 队列；<br>Commaction Atomic Release Output, Disable Input and Add GC Queue;

PSD 和质量辅助逻辑位于 `internal/application/analysis.go`；完整的 Epoch 和 ERP 用例位于 `analysis_queries.go`。HTTP handler 只保留传输参数校验、审计、错误映射和响应序列化。

PSD and quality helpers live in `internal/application/analysis.go`; complete epoch and ERP use cases live in `analysis_queries.go`. HTTP handlers retain only transport validation, auditing, error mapping, and response serialization.

`eegdb-storage/internal/db`的存储执行套件在`options.go`中保持配置,`runtime.go`中运行统计,`channel_metadata.go`中通道目录助手,`recovery.go`中WAL恢复协调,`flush.go`中清晰的冲浪管弦. `study_catalog.go`中运行了研究编目操作. `db.go`拥有数据库寿命周期并读取了紧凑的核心信号集. EDF导入管弦活于`edf_import.go`中,流/批回写活于`signal_write.go`中. 输入的询问,事件,导入的恢复,收缩,保存,存储GC都有自己的焦点文件.

The storage implementation package `eegdb-storage/internal/db` keeps configuration in `options.go`, operational statistics in `runtime.go`, channel catalog helpers in `channel_metadata.go`, WAL recovery coordination in `recovery.go`, and explicit flush orchestration in `flush.go`. Study catalog operations live in `study_catalog.go`. `db.go` owns the database lifecycle and the compact set of core signal reads. EDF import orchestration lives in `edf_import.go`, and streaming/batch writes live in `signal_write.go`. Typed queries, events, import resume, compaction, retention, and storage GC have their own focused files.

数据库包将配置放在 `options.go`，运行统计放在 `runtime.go`，通道目录辅助逻辑放在 `channel_metadata.go`，WAL 恢复协调放在 `recovery.go`，显式 flush 编排放在 `flush.go`。Study catalog 操作位于 `study_catalog.go`；`db.go` 负责数据库生命周期和精简的核心信号读取；EDF 导入编排位于 `edf_import.go`；流式和批量写入位于 `signal_write.go`。类型化查询、事件、导入恢复、compaction、保留策略和存储 GC 分别使用独立文件。

The database package is configured in `options.go`, running statistics in `runtime.go`, the channel directory aid logic is in `channel_metadata.go`, WAL restores coordination in `recovery.go`, with a graphic flush organized in `flush.go`.Study catalog operations are in `study_catalog.go`; `db.go` are responsible for the life cycle of the database and streamlined core signal reading; EDF imports are organized in `edf_import.go`; current and batch writing at `signal_write.go`.

## Cross-cutting services / 横切服务

- `pkg/logging`：进程 logger 创建、运行时级别、性能指标、日志文件所有权、路由和轮转。<br>`pkg/logging`: process logger construction, runtime levels, performance metrics, log-file ownership, routing, and rotation.
- `pkg/auth`：认证和授权。<br>`pkg/auth`: authentication and authorization.
- `pkg/audit`：持久化审计记录。<br>`pkg/audit`: durable audit records.
- `pkg/ipallow`：网络允许列表解析和匹配。<br>`pkg/ipallow`: network allow-list parsing and matching.
- `eegdb-storage` 模块根：受支持的 EEG 公共领域类型和值转换；`internal/domain` 保存其实现。<br>`eegdb-storage` module root: supported public EEG domain types and value conversions; `internal/domain` contains their implementation.
- `eegdb-storage/internal/idgen`：存储侧 Study ID 生成。<br>`eegdb-storage/internal/idgen`: storage-side study identifier generation.
- `pkg/requestctx`：通过 `context.Context` 传递请求关联值。<br>`pkg/requestctx`: request correlation values carried by `context.Context`.

数据库身份通过请求 context 和 `db.Options` 传递。认证使用全局账户库并解析所选数据库的当前授权；审计记录始终包含 `database_id`；每个持久化 Database 的 Prometheus 存储和 catalog 指标都带有 `database_id` 标签。

Database identity is carried through request context and `db.Options`. Authentication uses the global account store and resolves the selected database's current grant, audit records always include `database_id`, and Prometheus storage/catalog metrics are emitted for every persisted Database with a `database_id` label.

不要添加职责不相关的共享 helper。优先使用职责单一的包，并保持依赖从编排层指向底层机制。

Avoid adding unrelated shared helpers. Prefer a focused package and keep dependencies pointing from orchestration toward lower-level mechanisms.

## Tests and generated files / 测试与生成文件

- 单位测试在他们测试的包裹旁边进行.<br>Unit tests live beside the package they test.
- HTTP 和 TCP 黑盒测试位于 `tests/integration`。<br>Black-box HTTP and TCP tests live under `tests/integration`.
- 共享 HTTP 测试 helper 位于 `internal/testutil`；黑盒测试 helper 与使用它们的集成测试放在一起。<br>Shared HTTP test helpers live under `internal/testutil`; black-box helpers are kept beside the integration tests that consume them.
- 测试输入位于 `testdata`。<br>Test inputs live under `testdata`.
- `docs` 下的 Swagger 文件通过 `make generate` 生成。<br>Swagger files under `docs` are generated with `make generate`.

- 单元测试与被测试包放在同一目录。<br>The unit test is placed in the same directory as the tested package.

`make build` 使用已提交的生成文件进行编译，不会修改源码树。CI 或发布准备阶段应运行 `make generate`，并确认生成结果已经提交。

`make build` compiles checked-in generated files and does not modify the source tree. CI or release preparation should run `make generate` and verify that the result is committed.
