# EEGDB 服务端

本仓库提供 EEG 数据库服务进程、命令行、HTTP/TCP 接口、多数据库管理、身份认证和后台任务。采样持久化通过版本化 Go 模块 `github.com/eegdb/eegdb-storage` 完成；本仓库只使用其公共 API。许可证：[Apache-2.0](LICENSE)。

## 启动

需要 Go 1.25、C 编译器及 CGO（EDF/WavPack 相关原生依赖）。

```bash
make build
cp config.example.yaml eegdb.yaml
openssl req -x509 -newkey rsa:4096 -nodes -keyout tls.key -out tls.crt -days 365 -subj /CN=localhost
./bin/eegdb serve --config eegdb.yaml
```

证书示例只用于本地。配置路径依次取 `--config`、`EEGDB_CONFIG`、`./eegdb.yaml`。首次交互启动会要求创建全局管理员。示例配置启用 HTTPS 8080 和 TLS TCP 8081，实际地址由配置决定。

```bash
./bin/eegdb database create research --config eegdb.yaml
./bin/eegdb database list --config eegdb.yaml
./bin/eegdb import /path/to/recording.edf --database research --config eegdb.yaml
./bin/eegdb check --config eegdb.yaml
```

HTTP/TCP 接口与认证示例见 [API.md](docs/API.md)，TCP 上传格式见 [docs/TCP_UPLOAD.md](docs/TCP_UPLOAD.md)。

## 架构设计

```text
cmd/eegdb（CLI、进程生命周期）
  → pkg/config + internal/bootstrap（配置与依赖组装）
  → internal/transport/httpapi、tcpapi（路由、协议、认证入口）
  → internal/application（用例、分析、传输文件、后台任务）
  → pkg/server（数据库目录、句柄及租约）
  → eegdb-storage 公共 API（持久化）
```

`pkg/auth` 管理密码、会话和逐库授权，`pkg/accountstore` 持久化账户；`pkg/logging` 和 `pkg/audit` 处理日志与审计。TCP 消息定义在 `proto/eegdb/v1/protocol.proto`，生成代码在 `internal/gen`。包边界详见 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)。

## 服务端存储结构

`storage.data_dir` 是服务进程的数据根目录：

```text
<data_dir>/
  accounts/meta.db              全局账户、授权、会话
  databases/<name>/             每个数据库独立目录
    meta/meta.db                Study、通道、事件和文件目录
    wal/                        采样写入日志
    sstables/                   不可变 .edb 段文件
  trash/                        删除数据库时移出的目录
```

新数据根目录会创建 `default` 数据库。`pkg/server/catalog.go` 管理数据库目录，`pkg/server/server.go` 管理句柄和租约。SQLite、WAL、SSTable 的内部格式由存储模块定义。

## 代码流程

1. **启动：** `cmd/eegdb` 读取配置并初始化日志；`internal/bootstrap` 组装服务、数据库和监听器。
2. **请求：** HTTP/TCP 入口解析协议与认证信息，校验目标数据库权限，取得数据库租约后调用 `internal/application`，最后编码响应并释放租约。
3. **写入：** CLI、HTTP 或 TCP 用例校验文件或批次，再通过存储 API 创建 Study、写入采样和事件。存储模块负责 WAL、flush 和段文件。
4. **查询：** 应用服务定位 Study，调用存储查询并执行需要的分析或导出。完整性检查和质量扫描等长任务由应用层管理取消和状态。

配置字段见 [config.example.yaml](config.example.yaml)，接口详情见 [API.md](docs/API.md)。
