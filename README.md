<a id="eegdb-服务端"></a>

# EEGDB 服务端 / EEGDB Server

本仓库提供 EEG/MEG 数据库服务进程、命令行、HTTP/TCP 接口、多数据库管理、身份认证和后台任务。采样持久化通过版本化 Go 模块 `github.com/EEG-DB/eegdb-storage` 完成；本仓库只使用其公共 API。本项目采用 [PolyForm Noncommercial 1.0.0](LICENSE) 或[商业授权](COMMERCIAL_LICENSE.md)。

This repository provides the EEG/MEG database server, command-line tools, HTTP/TCP interfaces, multi-database management, authentication, and background jobs. Sample persistence uses the versioned Go module `github.com/EEG-DB/eegdb-storage` through its public API. This project is available under [PolyForm Noncommercial 1.0.0](LICENSE) or a separate [Commercial License](COMMERCIAL_LICENSE.md).

## 科研数据服务 / Research data services

服务端 HTTP 接口支持[人员登记和复核](docs/PEOPLE.md)、[独立标注、多人盲标和共识发布](docs/ANNOTATIONS.md)、[文件与波形查重](docs/DUPLICATES.md)、[按人员划分和冻结数据集](docs/DATASETS.md)以及[跨记录窗口读取](docs/windows.md)。管理人员先登记已核验的人员编号。数据集可选择精确的已发布标注版本，也可只冻结波形。

The HTTP API supports administrator-reviewed identity links, independent annotation revisions, blinded review, duplicate checks, subject-level dataset splits, and batched reads. An explicit snapshot ID reads frozen signals even if the live study changes.

<a id="快速开始"></a>

## 快速开始 / Quick start

以下命令在 Bash 中运行。需要 Go 1.25、C 编译器、Make、OpenSSL、curl 和 jq。构建使用 `go.mod` 中的版本化依赖。

Run these commands in Bash with Go 1.25, a C compiler, Make, OpenSSL, curl, and jq installed. The build uses the dependency versions declared in `go.mod`.

```bash
make build
cp config.example.yaml eegdb.yaml
openssl req -x509 -newkey rsa:4096 -nodes -keyout tls.key -out tls.crt \
  -days 30 -subj /CN=localhost -addext 'subjectAltName=DNS:localhost,IP:127.0.0.1'
./bin/eegdb serve --config eegdb.yaml
```

首次交互启动会提示创建全局管理员，并创建 `default` 数据库。示例配置允许本机通过 HTTPS 8080 和 TLS TCP 8081 访问。此自签名证书用于本地开发。配置路径依次取 `--config`、`EEGDB_CONFIG`、`./eegdb.yaml`。无交互部署的账号初始化见 [API 认证说明](docs/API.md#认证默认开启)。

The first interactive startup prompts you to create a global administrator and creates the `default` database. The example configuration permits local access over HTTPS on port 8080 and TLS TCP on port 8081. The self-signed certificate is for local development. Configuration lookup follows `--config`, `EEGDB_CONFIG`, then `./eegdb.yaml`. For unattended account setup, see [API authentication](docs/API.md#认证默认开启).

在另一个终端中，从服务端仓库根目录生成合成 EDF、安装客户端并上传。示例假定 `eegdb_client_py` 与服务端仓库同级。将 `admin` 换成启动时创建的用户名。

In another terminal, generate a synthetic EDF file from the server repository root, install the client, and upload the file. This example assumes `eegdb_client_py` is a sibling checkout. Replace `admin` with the username created during startup.

```bash
CGO_ENABLED=1 go run ./cmd/gentestfixtures
python3 -m venv .venv
source .venv/bin/activate
python -m pip install ../eegdb_client_py

EEGDB_USER=admin
read -rsp 'EEGDB password: ' EEGDB_PASSWORD; printf '\n'
export SSL_CERT_FILE="$PWD/tls.crt"
eegdb-client --database default --username "$EEGDB_USER" \
  --password "$EEGDB_PASSWORD" upload testdata/sample.edf --lab demo
```

用同一账户通过 HTTP 登录并查询刚上传的记录。返回的 `study_ids` 列表包含后续查询所需的 Study ID。

Log in over HTTP with the same account and query the uploaded recording. The returned `study_ids` list contains the Study IDs used by subsequent queries.

```bash
HTTP_URL=https://localhost:8080
ACCESS_TOKEN=$(
  jq -n --arg username "$EEGDB_USER" --arg password "$EEGDB_PASSWORD" \
    '{username: $username, password: $password}' |
  curl --fail --silent --show-error --cacert ./tls.crt \
    -H 'Content-Type: application/json' --data-binary @- "$HTTP_URL/api/v1/auth/login" |
  jq -er .access_token
)
unset EEGDB_PASSWORD
curl --fail --cacert ./tls.crt -H "Authorization: Bearer $ACCESS_TOKEN" \
  "$HTTP_URL/api/v1/databases/default/studies"
```

更多查询、写入和导出示例见 [HTTP API](docs/API.md)，TCP 格式见 [TCP 上传与下载](docs/TCP_PROTOBUF_V1.md)，开发和运维资料见 [文档索引](docs/README.md)。

See the [HTTP API](docs/API.md) for query, write, and export examples, the [TCP protocol](docs/TCP_PROTOBUF_V1.md) for upload and download, and the [documentation index](docs/README.md) for development and operations guides.

<a id="架构设计"></a>

## 架构设计 / Architecture

```text
cmd/eegdb（CLI、进程生命周期）
  → pkg/config + internal/bootstrap（配置与依赖组装）
  → internal/transport/httpapi、tcpapi（路由、协议、认证入口）
  → internal/application（用例、分析、传输文件、后台任务）
  → pkg/server（数据库目录、句柄及租约）
  → eegdb-storage 公共 API（持久化）
```

`pkg/auth` 管理密码、会话和逐库授权，`pkg/accountstore` 持久化账户；`pkg/logging` 和 `pkg/audit` 处理日志与审计。TCP 消息定义在 `proto/eegdb/v1/protocol.proto`，生成代码在 `internal/gen`。包边界详见 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)。

`pkg/auth` manages passwords, sessions, and per-database permissions. `pkg/accountstore` persists accounts, while `pkg/logging` and `pkg/audit` handle logging and audit records. TCP messages are defined in `proto/eegdb/v1/protocol.proto`, with generated Go code in `internal/gen`. See [architecture](docs/ARCHITECTURE.md) for package boundaries.

<a id="服务端存储结构"></a>

## 服务端存储结构 / Service-end storage structure

`storage.data_dir` 是服务进程的数据根目录：

`storage.data_dir` is the server's data root directory.

```text
<data_dir>/
  accounts/meta.db              全局账户、授权、会话
  platform/platform.db          人员映射、标注、审核任务和数据集清单
  platform/signals/             已冻结的信号副本，同库版本间复用
  databases/<name>/             每个数据库独立目录
    platform.id                 区分同名数据库的不同实例
    meta/meta.db                Study、通道、事件和文件目录
    wal/                        采样写入日志
    sstables/                   不可变 .edb 段文件
  trash/                        删除数据库时移出的目录
```

新数据根目录会创建 `default` 数据库。`pkg/server/catalog.go` 管理数据库目录，`pkg/server/server.go` 管理句柄和租约。SQLite、WAL、SSTable 的内部格式由存储模块定义。

A new data root includes a `default` database. `pkg/server/catalog.go` manages the database catalog, and `pkg/server/server.go` manages handles and leases. The storage module defines the internal SQLite, WAL, and SSTable formats.

<a id="代码流程"></a>

## 代码流程 / Code flow

1. **启动：** `cmd/eegdb` 读取配置并初始化日志；`internal/bootstrap` 组装服务、数据库和监听器。<br>**Launch:** `cmd/eegdb` Read and initialize the configuration log; `internal/bootstrap` assembly services, databases and listeners.
2. **请求：** HTTP/TCP 入口解析协议与认证信息，校验目标数据库权限，取得数据库租约后调用 `internal/application`，最后编码响应并释放租约。<br>**requests:** HTTP/TCP Access Analysis Protocol and Authentication Information; Validation of Target Database Permissions; Called `internal/application` upon acquisition of the database lease, final coding to respond to and release the lease.
3. **写入：** CLI、HTTP 或 TCP 用例校验文件或批次，再通过存储 API 创建 Study、写入采样和事件。存储模块负责 WAL、flush 和段文件。<br>**writes:** CLI, HTTP or TCP. Creates Study, write sampling and events by storing API using case-checking files or batches. The storage module is for WAL, flush and paragraph files.
4. **查询：** 应用服务定位 Study，调用存储查询并执行需要的分析或导出。完整性检查和质量扫描等长任务由应用层管理取消和状态。<br>**Query:** Application Service Positioning Study, calling for storage queries and performing the analysis or export required. Long missions such as completeness check and quality scan are cancelled and conditioned by application layer management.

配置字段见 [config.example.yaml](config.example.yaml)，接口详情见 [API.md](docs/API.md)。

See [config.example.yaml](config.example.yaml) for configuration fields and [API.md](docs/API.md) for interface details.
