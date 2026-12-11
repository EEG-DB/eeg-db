# EEGDB test layout

EEGDB采用了标准的Go混合测试布局.

EEGDB uses the standard Go hybrid test layout.

<a id="unit-and-package-tests"></a>

## 单元和包件测试 / Unit and package tests

对一个软件包的测试停留在 `*_test.go` 执行边上。 这些测试覆盖解析器、 解码器、 算法、 内部状态过渡、 边界条件和软件包- 私人行为 。

Tests for one package stay beside the implementation as `*_test.go`. These cover parsers, codecs, algorithms, internal state transitions, boundary conditions, and package-private behavior.

运行方式 :

Run them with:

```bash
go test ./pkg/... ./cmd/...
```

## Integration tests

交叉组件和黑盒协议测试在 `tests/integration` 下进行:

Cross-component and black-box protocol tests live under `tests/integration`:

```text
tests/integration/
├── httpapi/   # HTTP CRUD, queries, import/export, metrics and diagnostics
└── tcpapi/    # TCP connection and protocol round trips
```

共享的数据库,服务器,客户端,定着和日志捕获都属于`internal/testutil`,而不是被复制到每个测试套件.

Shared databases, servers, clients, fixtures, and log capture belong under `internal/testutil` rather than being copied into each test suite.

以 :

Run integration tests with:

```bash
go test ./tests/integration/...
```

运行一切与:

Run everything with:

```bash
go test ./...
```

要将黑盒集成覆盖归属到服务器包上,请使用:

To attribute black-box integration coverage back to the server packages, use:

```bash
go test -covermode=atomic -coverpkg='./pkg/...,./cmd/eegdb' -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

CI对生产包实行60%的总覆盖率。

CI enforces a 60% aggregate coverage floor for the production packages.

静态二进制固定器仍保存在 `testdata` 根目录下。测试应更倾向于 `t.TempDir()` 生成的数据库和临时文物 。

Static binary fixtures remain under the root `testdata` directory. Tests should prefer `t.TempDir()` for generated databases and temporary artifacts.
