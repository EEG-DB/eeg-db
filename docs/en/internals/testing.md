# Server verification

[Documentation](../../../README.en.md#documentation) · [Internals](README.md) · [简体中文](../../zh-CN/internals/testing.md)

| Target | Command |
| --- | --- |
| Build | `make build` |
| Server | `make test` |
| Races | `make test-race` |
| Transports | `make test-protocol` |
| Protocol parity | `make check-python-protocol` |
| Studio integration | `make test-studio` |
| Coverage | `go test -covermode=atomic -coverpkg=./internal/...,./pkg/... -coverprofile=coverage.out ./...` |

[Test layout](../../../tests/README.en.md) · [Studio](https://github.com/EEG-DB/eegdb-studio)

Use Go 1.25, a CGO toolchain, Make and the sibling Go workspace. Select commands from the table at the server root. The full suite generates synthetic files and runs package and integration tests in temporary databases. The protocol check compares Studio bindings and golden frames without modifying them. For generation, install `grpcio-tools==1.73.1` and run `make sync-python-protocol` to lint with Buf, generate and synchronize both artifacts. `make swagger` generates OpenAPI. Install Studio dependencies before running its core tests.

[Architecture](architecture.md)
