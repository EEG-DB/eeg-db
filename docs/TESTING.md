# EEGDB Testing Guide

This document describes the tests that exist in the current repositories and
how to run them. Storage implementation tests belong to the independent
[`eegdb-storage`](https://github.com/eegdb/eegdb-storage) module; its packages
are under Go's `internal/` boundary and cannot be imported by EEGDB or other
external modules. Run those tests from the storage checkout.

## Requirements

- Go 1.25 or newer.
- `gcc` and `CGO_ENABLED=1` for native EDF/WavPack dependencies.
- Python 3 and the sibling `eegdb_client_py` checkout for Python protocol synchronization
  and uploader end-to-end tests.

## Run EEGDB tests

Run unit and black-box integration tests (the target regenerates test fixtures):

```sh
make test
```

Run only Go package tests without regenerating fixtures:

```sh
make test-unit
```

Run HTTP/TCP integration tests, protocol tests, or the race suite:

```sh
make test-integration
make test-protocol
make test-race
```

`make test-integration` generates fixtures before execution. `make test-protocol`
checks the HTTP/TCP frame and payload packages without starting a listener.

## Run storage tests

From the `eegdb-storage` repository:

```sh
go test ./... -count=1
```

Storage tests cover the module-root Store facade and the internal database,
metadata, WAL/MemTable, SSTable, EDF import/export, quality, cold-storage,
maintenance, and logging implementations. Use `go test -race ./...` when
checking concurrent storage changes. Implementation package paths such as
`internal/db` are module-private and are not supported import paths for clients.

## Python protocol and end-to-end checks

The Python client contains generated Protobuf bindings and golden TCP frames
that must match EEGDB's `proto/eegdb/v1/protocol.proto`:

```sh
make check-python-protocol
make e2e-uploader-edf
```

Use `make sync-python-protocol` only when intentionally regenerating and
synchronizing those artifacts. The end-to-end target requires the sibling
Python client environment and generated fixtures. Set `PYTHON` for the protocol targets if Python 3 uses a different executable name.

## Benchmarks

Storage benchmarks live in `eegdb-storage`. The current database benchmarks
can be run with:

```sh
cd /path/to/eegdb-storage
go test -bench=. -benchmem ./internal/db
```

The compression comparison utility lives in `eegdb-storage/cmd/compare-compression`; run it from the storage module to exercise its public import and EDB reader APIs.

## Test ownership

| Area | Repository / location | What it exercises |
|---|---|---|
| HTTP and TCP handlers, auth, middleware, frame parsing | EEGDB `internal/transport/{httpapi,tcpapi}` | Transport validation and protocol behavior |
| Cross-layer HTTP and TCP behavior | EEGDB `tests/integration/{httpapi,tcpapi}` | Server startup, authentication, upload, query, analysis, and administration |
| Application use cases and bootstrap | EEGDB `internal/application`, `internal/bootstrap` | Service composition and transport-independent behavior |
| Storage API and persistence internals | `eegdb-storage` root and `internal/` | Store behavior, WAL recovery, concurrency, file formats, imports, maintenance |
| Wire schema and shared TCP fixtures | EEGDB `proto/eegdb/v1` plus Python client generated files | Protobuf compatibility and golden frames |

## 接口与绑定验证

HTTP 路由以 `internal/transport/httpapi/routes.go` 和生成的 OpenAPI 为准，TCP 消息以 `proto/eegdb/v1/protocol.proto` 为准。接口测试同时检查响应字段、样本数量、数值和持久化结果。每个场景使用独立临时数据库目录。

- 基础流程覆盖创建 Study、写入各类型样本、flush、关闭重开、按 `[start,end)` 读取，以及事件和元数据读回。
- HTTP/TCP 用例覆盖认证、逐库授权、IP allowlist、超时、查询上限、非法帧与错误字段。拒绝请求后核对既有数据。
- 边界用例覆盖空区间、首尾范围、稀疏数据、INT24 值域、无效句柄、重复关闭、任务取消和并发读取。并发变更运行 race suite。
- EDF/BDF 用例使用生成的 fixture。可选真实录音需记录来源、输入哈希和固定抽样索引。服务端使用 Python TCP 上传，storage 绑定调用本地导入 API。跨接口验证在关闭原句柄后进行。

在 storage 仓库根目录运行绑定检查。C SDK 脚本默认生成合成 BDF+，Python 和 .NET 用例可共用同一份 fixture。

```bash
EEGDB_BINDING_TMP="$(mktemp -d)"
export EEGDB_REAL_EDF="$(go run ./cmd/gentestbindingfixture "$EEGDB_BINDING_TMP/fixture")"
./scripts/test_c_sdk.sh
./scripts/build_c_sdk.sh "$EEGDB_BINDING_TMP/c-sdk"
export EEGDB_STORAGE_LIB="$EEGDB_BINDING_TMP/c-sdk/libeegdb-storage.so"
PYTHONPATH=bindings/python python3 -m unittest discover -s bindings/python/tests -v
LD_LIBRARY_PATH="$EEGDB_BINDING_TMP/c-sdk" dotnet run --project bindings/dotnet/SmokeTest/SmokeTest.csproj
```

以上库路径适用于 Linux。macOS 使用 `.dylib` 和 `DYLD_LIBRARY_PATH`。准备项目要求的 .NET runtime、CMake 和 pkg-config。运行 Python 测试时检查实际执行数和 skip 原因。

构建 wheel 后在新环境安装，并在未设置 `EEGDB_STORAGE_LIB` 的进程中实例化 `Storage`，验证原生库自动加载。具体构建步骤见 storage 的 [Python 文档](https://github.com/eegdb/eegdb-storage/tree/main/bindings/python)。跨仓库开发可显式指定包含相关模块的 `GOWORK` 路径。验证已声明的依赖版本时使用 `GOWORK=off`。
