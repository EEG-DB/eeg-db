# 服务端验证 / Server verification

使用 Go 1.25、支持 CGO 的 C 编译器、Make 和[工作区](../README.md)。在服务端根目录按目标选用下列命令。`make test` 生成合成文件，运行包测试和 HTTP/TCP 集成测试。`make test-race` 用于检测并发访问。测试库使用临时目录。

`make check-python-protocol` 只比较 Studio 的 Python 绑定与黄金帧。需要生成代码时为 Python 安装 `grpcio-tools==1.73.1`，使用 `make sync-python-protocol` 做 Buf 检查、生成绑定和帧并同步同级 Studio。`make swagger` 从 HTTP 声明生成 OpenAPI。运行 `make test-studio` 之前按 Studio README 安装依赖。

| 目标 / Target | 命令 / Command |
| --- | --- |
| 构建 / Build | `make build` |
| 服务端 / Server | `make test` |
| 竞态 / Races | `make test-race` |
| 传输层 / Transports | `make test-protocol` |
| 协议一致性 / Protocol parity | `make check-python-protocol` |
| Studio 集成 / Studio integration | `make test-studio` |
| 覆盖率 / Coverage | `go test -covermode=atomic -coverpkg=./internal/...,./pkg/... -coverprofile=coverage.out ./...` |

[测试布局 / Test layout](../tests/README.md) · [Studio](https://github.com/EEG-DB/eegdb-studio)

协议变更后同时核对 [Envelope 表](TCP_PROTOBUF_V1.md)、[黄金帧](../tests/testdata/tcp_protobuf_v1/README.md)和客户端绑定。HTTP 变更请核对 [API 路由与权限](API.md)、生成的 OpenAPI 以及[认证请求测试](../internal/testutil/httpapi/README.md)。

## English

Use Go 1.25, a CGO toolchain, Make and the sibling Go workspace. Select commands from the table at the server root. The full suite generates synthetic files and runs package and integration tests in temporary databases. The protocol check compares Studio bindings and golden frames without modifying them. For generation, install `grpcio-tools==1.73.1` and run `make sync-python-protocol` to lint with Buf, generate and synchronize both artifacts. `make swagger` generates OpenAPI. Install Studio dependencies before running its core tests.

[请求路径 / Architecture](ARCHITECTURE.md) · [文档目录 / Guides](README.md)
