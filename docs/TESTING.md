# EEGDB Testing Guide

本文描述了当前仓库中存在的测试以及如何运行这些测试. 存储执行测试属于独立的[`eegdb-storage`](https://github.com/EEG-DB/eegdb-storage)模块;其软件包位于Go的`internal/`边界下,不能被EEGDB或其他外部模块所导入. 从存储检查中运行这些测试.

This document describes the tests that exist in the current repositories and how to run them. Storage implementation tests belong to the independent [`eegdb-storage`](https://github.com/EEG-DB/eegdb-storage) module; its packages are under Go's `internal/` boundary and cannot be imported by EEGDB or other external modules. Run those tests from the storage checkout.

<a id="requirements"></a>

## 环境要求 / Requirements

- 去1.25或更新。<br>Go 1.25 or newer.
- `gcc`和`CGO_ENABLED=1`用于本土的EDF/WavPack属地.<br>`gcc` and `CGO_ENABLED=1` for native EDF/WavPack dependencies.
- Python 3和Sibody `eegdb_client_py`对Python协议同步和上传器端到端测试的检出.<br>Python 3 and the sibling `eegdb_client_py` checkout for Python protocol synchronization and uploader end-to-end tests.

## Run EEGDB tests

运行单元和黑盒集成测试(目标再生测试测试数据):

Run unit and black-box integration tests (the target regenerates test fixtures):

```sh
make test
```

只运行 Go 包测试而不重生固定器 :

Run only Go package tests without regenerating fixtures:

```sh
make test-unit
```

运行 HTTP/TCP 集成测试,协议测试,或种族套件:

Run HTTP/TCP integration tests, protocol tests, or the race suite:

```sh
make test-integration
make test-protocol
make test-race
```

`make test-integration`在执行前生成测试数据. `make test-protocol`在没有启动收听器的情况下检查了HTTP/TCP帧和有效载荷包.

`make test-integration` generates fixtures before execution. `make test-protocol` checks the HTTP/TCP frame and payload packages without starting a listener.

<a id="run-storage-tests"></a>

## 运行存储测试 / Run storage tests

从`eegdb-storage`仓库:

From the `eegdb-storage` repository:

```sh
go test ./... -count=1
```

存储测试覆盖模块- root Store 外观以及内部数据库、 元数据、 WAL/ MemTable、 SSTable、 EDF/BDF 导出、 质量、 冷存储、 维护、 记录执行。 在检查同时的存储更改时使用 `go test -race ./...` 。 如 `internal/db` 等执行软件包路径是模块- 私有的, 不支持客户的导入路径 。

Storage tests cover the module-root Store facade and the internal database, metadata, WAL/MemTable, SSTable, EDF/BDF export, quality, cold-storage, maintenance, and logging implementations. Use `go test -race ./...` when checking concurrent storage changes. Implementation package paths such as `internal/db` are module-private and are not supported import paths for clients.

<a id="python-protocol-and-end-to-end-checks"></a>

## Python 协议和端对端检查 / Python protocol and end-to-end checks

Python客户端包含生成的Protobuf绑定和金色的TCP框架,它们必须匹配EEGDB的`proto/eegdb/v1/protocol.proto`:

The Python client contains generated Protobuf bindings and golden TCP frames that must match EEGDB's `proto/eegdb/v1/protocol.proto`:

```sh
make check-python-protocol
make e2e-uploader-edf
```

只当有意再生并同步这些文物时使用 `make sync-python-protocol`。 端到端目标需要兄弟姐妹 Python 客户端环境和生成测试数据。 如果 Python 3 使用不同的可执行名称, 请为协议目标设置 `PYTHON` 。

Use `make sync-python-protocol` only when intentionally regenerating and synchronizing those artifacts. The end-to-end target requires the sibling Python client environment and generated fixtures. Set `PYTHON` for the protocol targets if Python 3 uses a different executable name.

## Benchmarks

存储基准在 `eegdb-storage` 中运行。当前数据库基准可以使用:

Storage benchmarks live in `eegdb-storage`. The current database benchmarks can be run with:

```sh
cd /path/to/eegdb-storage
python3 scripts/benchmark.py --output /tmp/storage-bench --count 3
```

存储基准覆盖公共 API 的写入落盘、读取和合并。文件直导仅供压缩基准使用。计时边界、真实 EDF/BDF 输入和报告格式见 `eegdb-storage/docs/BENCHMARK.md`。

The storage suite measures public write/flush, read and compaction APIs. Direct file import is confined to compression benchmarks. See `eegdb-storage/docs/BENCHMARK.md` for timing boundaries, real EDF/BDF inputs and report formats.

## Test ownership

| Area | Repository / location | 它的练习<br>What it exercises |
|---|---|---|
| HTTP 和 TCP 处理器、 认证、 中间软件、 框架解析<br>HTTP and TCP handlers, auth, middleware, frame parsing | EEGDB `internal/transport/{httpapi,tcpapi}` | 运输验证和协议行为<br>Transport validation and protocol behavior |
| 跨层 HTTP 和 TCP 行为<br>Cross-layer HTTP and TCP behavior | EEGDB `tests/integration/{httpapi,tcpapi}` | 服务器启动、认证、上传、查询、分析和管理<br>Server startup, authentication, upload, query, analysis, and administration |
| 应用程序用例和拖带<br>Application use cases and bootstrap | EEGDB `internal/application`, `internal/bootstrap` | 服务构成和运输独立行为<br>Service composition and transport-independent behavior |
| API和持久性内部储存<br>Storage API and persistence internals | `eegdb-storage` root and `internal/` | 存储行为、 WAL 恢复、 货币、 文件格式、 导入、 维护<br>Store behavior, WAL recovery, concurrency, file formats, imports, maintenance |
| 电线计划和共享的 TCP 测试数据<br>Wire schema and shared TCP fixtures | EEGDB `proto/eegdb/v1` 加上 Python 客户端生成文件<br>EEGDB `proto/eegdb/v1` plus Python client generated files | Protobuf 相容性和金相框<br>Protobuf compatibility and golden frames |

<a id="接口与绑定验证"></a>

## 接口与绑定验证 / Interface and binding authentication

HTTP 路由以 `internal/transport/httpapi/routes.go` 和生成的 OpenAPI 为准，TCP 消息以 `proto/eegdb/v1/protocol.proto` 为准。接口测试同时检查响应字段、样本数量、数值和持久化结果。每个场景使用独立临时数据库目录。

The HTTP route is based on `internal/transport/httpapi/routes.go` and the generated OpenAPI, while the TCP message is based on `proto/eegdb/v1/protocol.proto`. The interface test also checks response fields, sample numbers, values and endurance results. Each scene uses an independent interim database directory.

- 基础流程覆盖创建 Study、写入各类型样本、flush、关闭重开、按 `[start,end)` 读取，以及事件和元数据读回。<br>The basic process covers the creation of Study, the writing of samples of various types, flush, the unopening, reading on `[start,end)`, and event and metadata reading back.
- HTTP/TCP 用例覆盖认证、逐库授权、IP allowlist、超时、查询上限、非法帧与错误字段。拒绝请求后核对既有数据。<br>HTTP/TCP uses case-by-case coverage of authentication, per-database authorization, IP allowlist, timeout, search caps, illegal frames and error fields.
- 边界用例覆盖空区间、首尾范围、稀疏数据、INT24 值域、无效句柄、重复关闭、任务取消和并发读取。并发变更运行 race suite。<br>Borders are routinely covered by empty space, front-end range, thin data, INT24 domains, invalid handles, repeat closes, job cancellation and reading.
- EDF/BDF 用例使用生成的 fixture。可选真实录音需记录来源、输入哈希和固定抽样索引。服务端使用 Python TCP 上传，storage 绑定调用本地导入 API。跨接口验证在关闭原句柄后进行。<br>EDF/BDF uses the generated fixture for example. The selected real recording requires recording of the source, entry into Hash and a fixed sample index. The service user uses Python TCP uploads, storage bound to local import API. Cross-interface authentication takes place after closing the original handle.

在 storage 仓库根目录运行绑定检查。C SDK 脚本默认生成合成 BDF+，Python 和 .NET 用例可共用同一份 fixture。

Run binding checks on the root directory in the storeage repository. C SDK scripts by default generate synthetic BDF+, Python and .NET to share the same texture.

```bash
EEGDB_BINDING_TMP="$(mktemp -d)"
export EEGDB_REAL_EDF="$(go run ./tests/gentestbindingfixture "$EEGDB_BINDING_TMP/fixture")"
./scripts/test_c_sdk.sh
./scripts/build_c_sdk.sh "$EEGDB_BINDING_TMP/c-sdk"
export EEGDB_STORAGE_LIB="$EEGDB_BINDING_TMP/c-sdk/libeegdb-storage.so"
PYTHONPATH=bindings/python python3 -m unittest discover -s bindings/python/tests -v
LD_LIBRARY_PATH="$EEGDB_BINDING_TMP/c-sdk" dotnet run --project bindings/dotnet/SmokeTest/SmokeTest.csproj
```

以上库路径适用于 Linux。macOS 使用 `.dylib` 和 `DYLD_LIBRARY_PATH`。准备项目要求的 .NET runtime、CMake 和 pkg-config。运行 Python 测试时检查实际执行数和 skip 原因。

The above library path applies to Linux. MacOS uses `.dylib` and `DYLD_LIBRARY_PATH`. The NET runtime, CMake and pkg-config requested by the preparation project are checked for actual execution numbers and causes of sskip while running Python tests.

构建 wheel 后在新环境安装，并在未设置 `EEGDB_STORAGE_LIB` 的进程中实例化 `Storage`，验证原生库自动加载。具体构建步骤见 storage 的 [Python 文档](https://github.com/EEG-DB/eegdb-storage/tree/main/bindings/python)。跨仓库开发可显式指定包含相关模块的 `GOWORK` 路径。验证已声明的依赖版本时使用 `GOWORK=off`。

Build a wheel that is installed in a new environment and exemplifies `Storage` in a process without setting `EEGDB_STORAGE_LIB`, authenticating the autoloading of the original library. See [Python 文档](https://github.com/EEG-DB/eegdb-storage/tree/main/bindings/python) for specific construction steps. Cross-repository development specifies a `GOWORK` path with associated modules. Use `GOWORK=off` when validating a declared dependent version.
