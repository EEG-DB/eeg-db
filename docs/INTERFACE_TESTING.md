# EEGDB 接口测试方法

本文定义服务端和 `eegdb-storage` 的 C、Python、C# 绑定接口如何做可重复的端到端验证。接口清单以服务端 `internal/transport/httpapi/routes.go`、`proto/eegdb/v1/protocol.proto` 和绑定公开头文件/类为准；新增接口时应同步补充本计划和自动化用例。

## 1. 测试范围与原则

覆盖 HTTP REST、TCP Protobuf、服务端管理/认证接口，以及 storage 的 C ABI、Python API、.NET API。测试从接口调用者视角验证请求校验、成功响应、错误响应、权限、持久化和跨重启读取。对同一业务流程使用独立数据库目录，避免接口间共享状态。

至少覆盖两类数据：

- 小型确定性 fixture：快速覆盖边界值、错误路径和精确读写断言。
- `$EEGDB_REAL_EDF_DIR` 中具有使用授权的 EDF/BDF 文件：覆盖真实 header、通道布局、记录时长、事件/注释和较大导入。该目录只读，所有数据库和导出产物写入临时目录。

不得仅以 HTTP 200、函数返回 nil 或进程退出码作为通过条件。成功路径应核对字段、样本数量及查询值；错误路径应核对稳定错误码/结构和无意外副作用。

## 2. 环境准备

仓库布局假定 `eeg-db`、`eegdb-storage`、`eegdb-codec` 是同级目录。Go 版本按三个模块的 `go.mod` 要求准备，启用 CGO 和 macOS Xcode Command Line Tools；另准备 Python 3、.NET 目标运行时、CMake、C 编译器。C SDK 的 pkg-config 用例需要 `pkg-config`。

依赖应通过本地 Go workspace 解析，避免把本仓库模块拉取为远端版本。测试目录、服务端口和数据库路径均应每次生成新的临时值。示例命令中的 `$ROOT` 指包含三个项目的工作区目录。

```sh
export ROOT="$(cd .. && pwd)"
export STORAGE="$ROOT/eegdb-storage"
export EEGDB_TEST_TMP="$(mktemp -d)"
cd "$EEGDB_TEST_TMP"
go work init "$ROOT/eeg-db" "$STORAGE" "$ROOT/eegdb-codec"
```

如果模块版本不一致，应在该临时 `go.work` 中针对需要的版本添加 `replace`，不要为测试改写各项目 `go.mod`。本仓库模块要求的 Go 版本可能触发 Go toolchain 自动切换，记录实际 `go version`。

构建 native C ABI 并设置共享库路径：

```sh
cd "$STORAGE"
GOWORK="$EEGDB_TEST_TMP/go.work" ./scripts/build_c_sdk.sh "$EEGDB_TEST_TMP/c-sdk"
export EEGDB_STORAGE_LIB="$EEGDB_TEST_TMP/c-sdk/libeegdb-storage.dylib" # macOS
```

Linux 上将动态库名换为 `.so`。可使用 `go run ./cmd/gentestfixtures` 生成的 `testdata/sample_misnamed.edf` 验证 BDF+ 格式探测。真实数据测试可选含多通道和事件注释的授权样本。验证扩展名与文件内容不一致时，接口应保留检测出的格式并返回提示，不应静默误判。

## 3. 公共测试数据与业务流程

每种绑定和服务端均运行以下基础流程，并使用不同的数据库目录及 study ID：

1. 打开/启动空数据库，列举 studies，预期为空。
2. 创建一个含多种数据类型的 study，列举并读取元数据；更新属性，再删除并确认不存在。
3. 写入 int16、int24、float32、float64、int64 样本，flush，关闭后重开，逐类型精确读取并比对。
4. 验证半开区间 `[start,end)`、空区间、首尾边界、稀疏区间、越界和错误 channel。
5. 写入、读取、替换事件；覆盖时间范围、channel、code/type 等过滤。
6. 执行信号快照、多通道读取、降采样、质量扫描/注释/汇总及完整性检查。
7. 用绑定或 HTTP 上传真实 EDF/BDF，核对 channels、sample rate、records、sample count、源文件 hash/格式，再抽样读取首、中、尾数据。
8. flush/关闭/重开，再重复读样本、事件和 metadata；导出 EDF/BDF 后重新导入，检查通道数、采样率、样本数和允许范围内的值误差。
9. 覆盖重复关闭、无效句柄、缺失文件、损坏文件、非法 JSON、非法数据范围、取消长任务等错误场景。

对真实数据不要逐点写死全文件值；至少核对样本数量、有限数值、非全零、重复读取一致，并把随机抽样索引固定在测试日志中以便复现。

## 4. EEGDB 服务端接口

### 4.1 HTTP REST

以 `GET /swagger/` 和 `docs/swagger.yaml` 作为请求/响应字段依据。测试时通过真实 listener 启动服务，而不只调用 handler。每个静态路由都应由路由契约测试与 OpenAPI 对齐；动态业务路由按以下资源组逐项执行成功、缺字段、非法字段、缺资源、未认证和无权限用例。

| 接口组 | 路由范围 | 主要断言 |
|---|---|---|
| 健康与诊断 | `/health`、`/metrics`、可配置 pprof | health 状态；metrics/pprof 启用开关和管理员权限 |
| 登录与账户 | `/api/v1/auth/*`、`/account/password` | 登录、登出、密码修改、过期/撤销 token、登录限流 |
| 用户和授权 | `/api/v1/admin/users/*`、`/admin/sessions/*`、permissions | 建用户、角色/密码、禁用/启用、会话撤销、database grant/revoke |
| study | `/studies*`、`/studies/{studyID}`、search | CRUD、过滤分页、重复 ID、无效 metadata |
| 导入导出 | Python client TCP 上传、`/studies/{studyID}/export` | 小文件和真实文件、异步状态/取消、格式识别、导出可再导入 |
| 信号读写 | `/channels/{channelID}/data`、`/channels/data`、`/batch`、`/flush` | 五种 datatype、区间、物理单位、稀疏多通道、快照一致性、并发写 |
| Arrow | `/channels/{channelID}/arrow` | schema、datatype、行数、范围和 Arrow 客户端可读 |
| 事件/分析 | events、trials、epochs、ERP、PSD、quality | 查询过滤、边界、空数据、非法参数、数值与响应 schema |
| 质量 | quality 查询/注释/scan/score(s) | CRUD、扫描异步任务、评分和筛选一致 |
| 管理与维护 | stats、admin/check、jobs、compact | 权限、任务生命周期、取消、完整性报告和状态 |
| 进程日志 | `/api/v1/process/admin/logging` | GET/PUT/PATCH，动态更新后日志配置与错误参数 |

安全与中间件需独立覆盖：认证关闭/开启、HTTP 与 TLS、错误凭证、只读/只写/admin 角色、未授权 database、IP allowlist、请求 ID、超时和最大查询样本限制。每个拒绝请求后读取资源确认没有副作用。

推荐集成入口：

```sh
cd "$ROOT/eeg-db"
GOWORK="$EEGDB_TEST_TMP/go.work" CGO_ENABLED=1 go test ./tests/integration/httpapi/... -count=1
```

完整 Go 服务端验证见 `TESTING.md` 的 `make test-unit`、`make test-integration`、`make test-protocol` 和 `make test-race`。HTTP 自动化测试应由 `routes.go` 的注册清单驱动，防止新增 route 漏测。

### 4.2 TCP Protobuf

以 `proto/eegdb/v1/protocol.proto` 为协议源，测试真实 TCP listener 和真实序列化 frame。至少覆盖握手版本协商、认证、heartbeat、close、错误 frame、未知/缺失字段兼容和多请求长连接。

对 schema 中每个 request/response 方法逐项检查：创建/列举/读取/搜索/更新/删除 study；写单样本/批量、读取普通/压缩批次、channel 查询；flush；读写事件；stats；错误响应。断言 Protobuf message 字段、datatype 编码、sample 数和 frame length。使用 `testdata/tcp_protobuf_v1/` golden frames 检查跨版本兼容，并由 Python 客户端再跑相同 golden case。

```sh
cd "$ROOT/eeg-db"
GOWORK="$EEGDB_TEST_TMP/go.work" CGO_ENABLED=1 go test ./tests/integration/tcpapi/... -count=1
GOWORK="$EEGDB_TEST_TMP/go.work" CGO_ENABLED=1 go test ./internal/transport/tcpapi/... -count=1
```

还应使用 Python client 执行连接、认证、上传真实 EDF、查询信号/事件、断线重连流程；检查两端 schema/golden fixtures 一致，不用仅靠单元级 encode/decode 代替互通测试。

## 5. C、Python、C# storage 绑定接口

三种绑定是本地 storage API，并不直接连接 EEGDB 网络服务端。每种绑定都要测其公开 API，并用同一业务场景与服务端结果交叉核对。测试共享的核心 API 包括 open/close、study CRUD、EDF 导入/恢复/取消/作业列表、EDF 导出、events、快照、多类型读写、chunk API（Python/.NET）、flush、quality 查询/变更/scan、integrity check。只读 EDB reader 单独覆盖 channels 和五种类型的范围读取。

| 绑定 | 自动化入口 | 验收重点 |
|---|---|---|
| C | `bindings/c/test.c`、`example.c`；`scripts/test_c_sdk.sh` | ABI 声明与生成 native header 一致；返回码/错误字符串/内存释放；并发读；半开区间；EDB reader；CMake、pkg-config 安装消费者能运行 |
| Python | `bindings/python/tests/` | `Storage` context manager 和自动库发现；所有类型范围/异常；EDF import result；异步任务 poll/cancel；chunk 迭代；wheel 安装后不设置 `EEGDB_STORAGE_LIB` 仍能加载 |
| C# | `bindings/dotnet/SmokeTest/` | P/Invoke ABI、UTF-8 JSON、数组 marshalling、`IDisposable`、async poll/cancel 和取消后清理；通过 C# API 操作真实 EDF 和读回样本 |

推荐执行：

```sh
cd "$STORAGE"
GOWORK="$EEGDB_TEST_TMP/go.work" ./scripts/test_c_sdk.sh
GOWORK="$EEGDB_TEST_TMP/go.work" CGO_ENABLED=1 ./scripts/build_python_wheel.sh "$EEGDB_TEST_TMP/wheel"
python3 -m pip install --target "$EEGDB_TEST_TMP/py" "$EEGDB_TEST_TMP/wheel"/*.whl
env -u EEGDB_STORAGE_LIB PYTHONPATH="$EEGDB_TEST_TMP/py" python3 -m unittest discover -s bindings/python/tests -v
DYLD_LIBRARY_PATH="$EEGDB_TEST_TMP/c-sdk" dotnet run --project bindings/dotnet/SmokeTest/SmokeTest.csproj
```

Python test 发现方式需留意：现有测试类按 `EEGDB_STORAGE_LIB` 环境变量决定是否跳过；验证 wheel 自动发现时应让测试代码对内置库进行实例化，或单独运行断言脚本并确认环境变量未设置，防止整个测试被 skip 后误报通过。macOS .NET 测试要安装项目目标 runtime，或明确设置 `DOTNET_ROLL_FORWARD=Major` 并记录实际 runtime。C smoke 脚本的 pkg-config 阶段需要安装 `pkg-config`，否则那一项应标记为未执行，不能算通过。

## 6. 跨接口一致性测试

使用相同 EDF 输入分别从 HTTP、C、Python、C# 导入独立副本，比较这些规范化字段：通道数/顺序/label/type/unit、采样率、每记录样本数、记录时长、索引范围、sample count、源格式、hash、events。对五种数据类型执行固定窗口读回；不同接口返回 JSON 的字段名可以不同，但语义值必须一致。

从一个接口写入后关闭，再由另一个接口读取，以验证磁盘格式、WAL 恢复、metadata 与 ABI 兼容。例如 Python 写数据、C# 读取，C 写事件、服务端查询，Python client 上传后通过 C EDB reader 读取导出的 `.edb`。每项互操作使用独立数据目录，失败时保存请求、响应、接口版本、Go/runtime 版本和数据库副本。

## 7. 失败用例与边界值

- 输入：空路径、不存在路径、目录路径、截断 EDF/BDF、错误 header、超大 header、EDF 扩展名但内容为 BDF+、非 UTF-8/Unicode 路径。
- 数值：NaN/Inf、int16/int24/int64 上下边界外、负/倒置区间、极大区间、空写入、写入索引溢出。
- 状态：重复创建 study、缺失 study/channel、关闭后的句柄、重复 close、任务完成后重复 poll/cancel。
- 协议/安全：超大 frame、截断/额外 frame、未知 enum、未认证、过期 token、错误角色、database permission 缺失。
- 并发：同时读取/写入不同和相同 channel；导入期间查询；关闭与任务 poll；重复取消；跑 race detector。

每个失败用例应定义预期的 HTTP status/错误 envelope、TCP ErrorResponse、C 返回码、Python exception 或 .NET exception，并确认错误不会破坏既有数据。

## 8. 执行分层与发布门槛

1. PR 快速门槛：Go unit、HTTP/TCP integration、协议 golden、Python 单元、C# smoke、C SDK smoke（含 CMake 和 pkg-config）。
2. 夜间/发布门槛：真实 EDF/BDF 全流程、所有绑定独立导入、跨接口互读、导出再导入、长时间并发/race、性能与大文件内存观察。
3. 平台矩阵：macOS arm64、macOS x86_64 原生运行、Linux amd64。macOS 两种架构分别检查 `file`/`lipo`、`otool -L`、wheel tag 与 dylib 架构；单架构 wheel 不能宣称 universal2。
4. 每次构建保存测试版本、commit、OS/架构、Go/Python/.NET/CMake 版本、测试文件 hash、各接口返回的 study metadata、integrity report 和失败日志。

## 9. 需要团队讨论并定案

1. 真实脑电样本是否可以进入 CI？它们可能包含可识别信息。默认只在受控本机/私有 runner 使用，CI 用脱敏或合成 fixture。
2. HTTP/TCP 是否应覆盖全部功能？目前许多高级 analysis/quality/admin 操作只在 HTTP 暴露；不要把 storage 绑定 API 误认为网络协议接口。
3. C# 当前是 .NET 8 目标；CI 应装 .NET 8 runtime，还是项目支持并测试向后 major roll-forward？建议明确支持矩阵，默认不要用 roll-forward 掩盖缺少目标 runtime。
4. Python wheel 是按 Python ABI/OS/架构分别发布，还是要求 universal2？后者要求其中的所有 dylib 都同时含 arm64 和 x86_64 slices。
5. 异步导入/导出、质量扫描、完整性检查的取消语义和允许的完成竞态，需要作为 API 契约写清并用一致用例验收。
6. 大文件验收阈值（最大文件、运行时、峰值内存）、浮点/有损编码误差容限、EDF 导出可接受的 metadata 损失，需要产品和数据使用方共同确认。

未定案前，测试报告应分别标记“通过”“失败”“未执行”“不适用”，并注明阻塞原因；不得把缺少工具、runtime 或被 skip 的用例统计为通过。
