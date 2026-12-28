# EEGDB Server

[English](README.en.md) · [快速开始](#快速开始) · [文档目录](#文档目录)

**EEGDB Server 是面向脑电、脑磁和多通道生理信号的网络数据库服务。** 客户端通过 TCP Protobuf 长连接选择数据库、上传信号、查询波形和读取冻结数据集。服务端基于 EEGDB Storage 管理多个库，按账户授权并记录审计日志。

[TCP 协议](docs/zh-CN/tcp-protocol/README.md) · [客户端接入](docs/zh-CN/clients/README.md) · [部署](docs/zh-CN/deploy/README.md) · [权限](docs/zh-CN/security/access.md) · [配置文件](config.example.yaml)

## 什么时候使用 Server

睡眠实验室有两批记录。采集人员需要上传，标注人员只参与其中一个项目，分析人员需要按固定版本提取训练窗口。让服务端持有数据库目录，客户端使用各自的账户连接，管理员就能按项目授权并追踪操作。

| 需求 | 嵌入式 Storage | Server |
| --- | --- | --- |
| 打开数据库 | 应用进程持有一个库实例 | 服务管理多个库，按请求或连接选择 |
| 访问控制 | 应用控制目录和调用者 | 全局账户与按库授予的读写权限 |
| 人员登记 | 独立登记或显式共享 | 多库共享 Catalog |
| 迁移 | 备份一个本地库 | 单库恢复或整套部署恢复 |

## 核心能力

- **多库管理**　每个库持有自己的记录、通道、标注与快照。通过离线命令创建、检查和备份数据库。
- **信号传输**　分批上传多种采样类型，按索引或时间范围查询。使用覆盖区间核对缺失点。
- **科研协作**　区分登录账户和受试者，保存个人标注版本，组织盲标并发布共识。
- **运行维护**　限制查询成本，关联访问日志和审计记录，通过指标和完整性检查定位异常。

## 系统架构

```mermaid
flowchart TD
    S[Studio] --> T[TLS TCP]
    C[Client] --> T
    H[Optional HTTPS] -.-> A
    T --> A[Session and permission checks]
    A --> M[Database manager]
    M --> D1[Storage: sleep]
    M --> D2[Storage: eeg]
    D1 --> R[Shared Catalog]
    D2 --> R
    A --> L[Audit log]
```

TCP 在握手时选择库，连接关闭时释放租约。列出可访问库时用单独的 `catalog_only` 连接。详见[请求路径](docs/zh-CN/internals/architecture.md)。

## 快速开始

使用 Go 1.25、支持 CGO 的 C 编译器、Git 和 Make。在空目录下载源码。已有三个同级仓库时跳过第一段。

```bash
git clone https://github.com/EEG-DB/eeg-db.git
git clone https://github.com/EEG-DB/eegdb-storage.git
git clone https://github.com/EEG-DB/eegdb-codec.git
```

```bash
if [ -f go.work ]; then
    go work use ./eeg-db ./eegdb-storage ./eegdb-codec
else
    go work init ./eeg-db ./eegdb-storage ./eegdb-codec
fi
cd eeg-db
make build
test -e eegdb.yaml || cp config.example.yaml eegdb.yaml
./bin/eegdb --config eegdb.yaml serve
```

首次交互启动按提示创建全局管理员。示例配置只允许回环地址，默认开启 TCP 8081。保持进程运行，在同机 Studio 中选择「连接服务器」，连接 `localhost:8081`，选择 `default` 并登录。

### 验证 TCP 连接

保持服务运行，在 `eeg-db` 目录另开终端。任选一个示例，将 `demo` 换成有测试库写权限的账户，按提示输入密码。默认连接 `localhost:8081` 并使用 `data/tls/ca.crt` 验证证书。每次运行都在目标库新建并保留一条合成记录。

**[Go](examples/tcp/go/main.go)**

```bash
go run ./examples/tcp/go -user demo -database default
```

**[Python 3.10+](examples/tcp/python/quickstart.py)**

```bash
python3 -m venv .venv
.venv/bin/python -m pip install -r examples/tcp/python/requirements.txt
.venv/bin/python examples/tcp/python/quickstart.py --user demo --database default
```

输出包含服务端分配的记录 ID 和以下校验结果。示例还会核对 4 个点都位于有效区间 `[0,4)`，其中索引 1 的零值是实际样本。

```text
verified: [12, 0, -8, 9]
```

## TCP Protobuf 协议

连接建立后，在 TLS 通道中发送 `HandshakeRequest` 选择数据库。若响应要求认证，使用账户密码或访问令牌。后续每条消息重复同一 `database_id`，以 `request_id` 匹配响应。换库时重新连接。

```mermaid
sequenceDiagram
    participant C as Client
    participant S as Server
    C->>S: TLS + HandshakeRequest
    S-->>C: HandshakeResponse
    opt auth_required
        C->>S: AuthRequest
        S-->>C: AuthResponse
    end
    C->>S: CreateStudyRequest
    S-->>C: CreateStudyResponse (study_id)
    C->>S: WriteBatchRequest
    S-->>C: WriteBatchResponse (written)
    C->>S: QueryChannelRequest
    S-->>C: QueryChannelResponse (samples_le, spans)
    C->>S: CloseRequest
```

### 消息帧

```text
EDB (3 bytes) | length (uint32 LE) | Envelope (length bytes) | CRC32C (uint32 LE)
```

长度只计算序列化的 Envelope，范围为 1 字节至 64 MiB。CRC32C 覆盖帧标识、长度和消息体。Envelope 携带协议版本 1、请求 ID、数据库 ID 和一个消息体。

[协议定义](proto/eegdb/v1/protocol.proto) · [帧样本](tests/testdata/tcp_protobuf_v1/README.md) · [消息清单](docs/zh-CN/reference/tcp-protobuf.md)

### 会话与请求

| 功能 | 消息 |
| --- | --- |
| 会话管理 | `HandshakeRequest`、`AuthRequest`、`HeartbeatRequest`、`CloseRequest` |
| 检索记录 | `ListStudiesRequest`、`SearchStudiesRequest`、`GetStudyRequest` |
| 采集事件 | `WriteEventsRequest`、`ReadEventsRequest` |
| 科研协作 | `PersonRequest`、`DuplicatesRequest`、`AnnotationRequest`、`DatasetRequest` |

服务端会按请求复核账户和权限。启用会话空闲超时后，可以发送心跳维持活动。操作结束后发送 `CloseRequest` 并关闭连接。

## 信号写入与查询

示例创建 256 Hz 的 F3 通道，将 4 个 INT16 原始值按小端顺序写入 `samples_le`。使用创建响应的 `study_id` 和通道 0，核对 `written=4` 后再查询。

| 数据类型 | 传输容器 | 每点字节数 |
| --- | --- | ---: |
| INT16 | int16 | 2 |
| INT24 | int32 | 4 |
| FLOAT32 | float32 | 4 |
| FLOAT64 | float64 | 8 |
| INT64 | int64 | 8 |

| 目标 | TCP 请求 | 读取要点 |
| --- | --- | --- |
| 浏览局部波形 | `QueryChannelRequest` | 按索引或相对微秒指定范围 |
| 下载长记录 | `ReadBatchRequest` | 按 `next_index` 逐页推进 |
| 压缩传输 | `ReadCompressedBatchRequest` | 核对载荷版本并按算法号解码 |
| 提取训练样本 | `WindowsRequest` | 指定多个窗口和可选的快照 ID |

### 压缩传输

服务端从 Storage 读取所请求的范围，再使用 Codec 编码。客户端核对 `payload_version=1`，按返回的 `compression_algorithm`、类型和点数解码 `compressed_data`，再用 `spans` 放回原始位置。空页仍按 `next_index` 推进，直到 `done`。

### 上传中断后如何继续

1. 保留服务端返回的记录 ID 和各通道最近确认的位置。重连时核对原数据库。
2. 用 `GetStudyRequest.include_coverage=true` 查询覆盖范围。超时可能发生在服务端已经写入之后。
3. TCP 续传时重新进入 `importing`，核对文件和传输令牌，补齐缺失范围。采集事件单独比对。
4. 核对写入数量、刷盘结果和覆盖范围后切换为 `ready`。详见[上传指南](docs/zh-CN/write-data/README.md)。

## 多库管理

在原工作目录停服后执行以下命令。选择一个未使用的库名。

```bash
./bin/eegdb database list
./bin/eegdb database create sleep
./bin/eegdb --database sleep check
```

检查完成后重新启动服务并单独授权。`--database` 的优先级高于 `EEGDB_DATABASE`，都未指定时单库命令使用 `default`。

```text
data/
├── accounts/
├── catalog/catalog.db
├── databases/
│   ├── default/
│   └── sleep/
├── tls/
└── audit.log
```

## 账户与权限

| 身份 | 可以做什么 | 附加条件 |
| --- | --- | --- |
| read | 查波形、读快照、查询匿名归属 | 仅限授权库和可见版本 |
| write | 上传、保存和发布标注、冻结数据集 | 核对所有者、任务阶段和人员分组 |
| 全局管理员 | 管理账户和授权、变更人员登记 | 操作人使用独立凭证 |

通过 [账户管理](docs/zh-CN/security/access.md)分配权限，再用目标账户核对可访问库列表。网络授权无法限制直接读取本地文件的进程，请同时保护数据目录和备份。

## 服务配置

配置按 `--config`、`EEGDB_CONFIG`、`./eegdb.yaml` 的顺序查找。以下为[示例配置](config.example.yaml)中的部分设置。修改时合并到已有配置段。

```yaml
server:
  http_enabled: false
  tcp_enabled: true
  tcp_port: 8081
  allowed_ips:
    - 127.0.0.1
    - ::1
storage:
  data_dir: ./data
query:
  max_samples: 1000000
  max_concurrent: 16
```

固定工作目录，避免相对路径指向另一个数据根。开放远程连接前核对允许地址和证书主机名，向客户端分发公开 CA。详见 [TLS 部署](docs/zh-CN/security/tls.md)。

## 科研协作

1. 采集人员保存服务端返回的 Study ID，按通道核对覆盖和事件。
2. 管理员[核验人员](docs/zh-CN/research/people.md)，研究人员[检查重复记录](docs/zh-CN/research/duplicates.md)。
3. 复核人分配至少两名标注者，收齐结果后[发布共识](docs/zh-CN/research/annotations.md)。
4. 同一人的记录留在同一分组，提交明确的 `split`，用[快照 ID](docs/zh-CN/research/datasets.md)读回固定版本。

## 性能、日志与审计

30 秒、256 Hz、16 通道的一窗占用 122,880 点预算。按示例的百万点上限，八窗需要 983,040 点，第九窗应另发。重叠与缺口都按请求宽度计费。

使用 TCP 的 `connection_id` 和 `request_id` [定位慢请求](docs/zh-CN/operations/observability.md)。对照客户端总耗时与服务端耗时，记录并发、编码和返回字节数。

[TCP 错误与恢复](docs/zh-CN/tcp-protocol/errors.md) · [排查连接问题](docs/zh-CN/operations/troubleshooting.md)

## 备份与恢复

单库备份用于原 Catalog 下恢复一个库。迁移整套部署时，停服后使用 `backup-all`，将 `restore-all` 指向隔离的空数据根。单独保管账户、配置、证书、冷数据和审计记录。

切换之前按[恢复演练](docs/zh-CN/operations/backup.md)逐库核对完整性、人员关系与冻结窗口。

## HTTP API（可选）

默认关闭 HTTP。需要管理账户和授权、接入 REST 客户端或读取监控指标时，在现有 `server` 段设置 `http_enabled: true` 并重启。示例 HTTPS 端口为 8080。

[HTTP 接口与示例](docs/zh-CN/reference/http-api.md) · [OpenAPI JSON](docs/swagger.json) · [YAML](docs/swagger.yaml)

## 文档目录

| 章节 | 在这里可以做什么 |
| --- | --- |
| [快速入门](docs/zh-CN/get-started/README.md) | 构建、启动并验证第一个实例 |
| [核心概念](docs/zh-CN/concepts/README.md) | 区分账户、数据库、记录和人员 |
| [部署](docs/zh-CN/deploy/README.md) | 选择数据目录并开放远程连接 |
| [数据库管理](docs/zh-CN/manage/README.md) | 离线创建、检查和维护数据库 |
| [认证与授权](docs/zh-CN/security/README.md) | 配置证书、账户、授权和会话 |
| [写入数据](docs/zh-CN/write-data/README.md) | 上传信号、事件并在中断后续传 |
| [查询数据](docs/zh-CN/query-data/README.md) | 批量读取实时或冻结窗口 |
| [科研协作](docs/zh-CN/research/README.md) | 登记人员、复核标注和冻结版本 |
| [TCP 协议](docs/zh-CN/tcp-protocol/README.md) | 帧、握手、认证、传输与错误处理 |
| [客户端接入](docs/zh-CN/clients/README.md) | 使用 Go 或 Python 接入 TCP |
| [运行维护](docs/zh-CN/operations/README.md) | 监控、备份、恢复和排错 |
| [参考手册](docs/zh-CN/reference/README.md) | 查询路由、协议、限制和配置 |
| [应用教程](docs/zh-CN/tutorials/README.md) | 从导入到团队复核 |
| [内部原理](docs/zh-CN/internals/README.md) | 追踪请求、租约与测试路径 |
| [性能测量](docs/zh-CN/benchmarks/README.md) | 区分网络开销和存储成本 |

## EEGDB 生态

| 组件 | 用途 |
| --- | --- |
| [Codec](https://github.com/EEG-DB/eegdb-codec) | 编码与解码信号块 |
| [Storage](https://github.com/EEG-DB/eegdb-storage) | 在应用进程中打开本地数据库 |
| [Server](https://github.com/EEG-DB/eeg-db) | 通过网络共享多个数据库 |
| [Studio](https://github.com/EEG-DB/eegdb-studio) | 导入文件、浏览波形和标注 |

## 开发与测试

```bash
make build
make test
python3 -m venv .venv
.venv/bin/python -m pip install -r examples/tcp/python/requirements.txt
.venv/bin/python scripts/check_docs.py --examples
```

[测试与协议生成](docs/zh-CN/internals/testing.md)

[文档维护与旧路径](docs/zh-CN/contributing.md)

## 授权协议

[PolyForm Noncommercial 1.0.0](LICENSE) · [商业授权](COMMERCIAL_LICENSE.md)
