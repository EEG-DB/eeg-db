# EEGDB

[English](README.md)

EEGDB 是一个面向 EEG 脑电数据的专用时序数据库。它以 Study 为中心组织元数据、密集多通道信号、事件和 EDF/BDF 导入数据，并使用针对科研工作负载设计的 SSTable 存储引擎。

它适合需要集中管理多通道记录、事件和实验元数据，并通过 API 或 Python 工具进行查询与分析的科研团队。当前版本以单机部署为主；如果需要多节点高可用或分布式扩展，请先查看[路线图](docs/ROADMAP.md)，确认能力符合需求。

## 许可证

EEGDB 使用 [Apache License 2.0](LICENSE)（SPDX：`Apache-2.0`）。这是 OSI 认可的开源许可证。再分发时请保留许可证和适用的版权声明；修改过的文件应注明变更。

## 功能概览

- 以 `Study` 为核心管理 EEG 记录，支持实验室、范式、设备、受试者/会话和自定义属性检索。
- 通过 [go-edflib](https://github.com/eegdb/go-edflib) 导入和导出 EDF、EDF+、BDF、BDF+，包括 EDF+ annotations。
- 支持 HTTP 和 TCP 写入，既可用于实时采集，也可用于客户端转换后的数据上传。
- 支持 `INT16`、`INT24`、`FLOAT32`、`FLOAT64`、`INT64` 和 `EVENT` 数据类型。
- 使用 SSTable、WAL、MemTable flush、后台 compaction、tombstone、retention 和延迟 GC。
- 包含多种压缩路径：Delta+BitPack、predictive Rice、多通道 Rice、Gorilla、FLAC、WavPack、LZ4、Zstd、DCT/DWT 有损压缩和事件字典编码。
- 支持索引范围读取、降采样、物理值转换、多通道查询、事件查询、Arrow 导出、NumPy helper 和 PyTorch Dataset 示例。
- 支持默认开启的账户密码认证、HTTPS 登录、全局用户、逐数据库 read/write 授权、短期 token，以及 HTTP/TCP TLS。
- 提供 metrics、运行时日志配置、完整性检查、compaction、账户管理、备份恢复和冷分层 offload 等运维能力。

## 当前状态

单机科研数据库主路径已经实现，事件、Trial、Epoch、ERP、PSD / 频段能量和质量分析 API
均已提供。剩余路线图见 [docs/ROADMAP.md](docs/ROADMAP.md)：

- Python EEG 格式与 BIDS 数据集适配器
- 更长期的分布式 / 企业级能力

## 环境要求

- Go 1.25 或更新版本
- `gcc` 和 `CGO_ENABLED=1`，用于 EDFlib 和 WavPack native 代码
- Bash，用于辅助脚本
- Python 3.10+，用于可选的上传器和客户端工具

WavPack C headers 现在由 `github.com/eegdb/eegdb-codec` 模块随 codec 源码提供。

项目由四个独立仓库组成：[服务端](https://github.com/eegdb/eegdb)、[嵌入式存储库](https://github.com/eegdb/eegdb-storage)、[编解码库](https://github.com/eegdb/eegdb-codec)和 [Python 网络客户端](https://github.com/eegdb/eegdb_client_py)。服务端以版本化 Go module 使用 storage 和 codec；Python、.NET 开发者可以独立使用 storage，无需运行 EEGDB 服务。

## 快速开始

```bash
make build
cp config.example.yaml eegdb.yaml
openssl req -x509 -newkey rsa:4096 -nodes -keyout tls.key -out tls.crt -days 365 -subj /CN=localhost
./bin/eegdb serve --config eegdb.yaml
```

此证书仅用于本机试用。访问本机 HTTPS API 时，可在 `curl` 命令中添加 `--cacert ./tls.crt`；部署到其他机器时应配置受客户端信任的证书，并相应设置 `server.tls_cert_file` 和 `server.tls_key_file`。

首次在交互式终端启动时，EEGDB 会在监听端口前主动提示设置全局管理员用户名、密码和确认密码，密码不会回显。

默认端口：

- HTTPS API：`https://localhost:8080`
- TLS TCP 二进制协议：`localhost:8081`
- Swagger UI：`https://localhost:8080/swagger/index.html`

进程数据目录是 Server 根目录；每个 Database 位于
`databases/<name>`，拥有独立的 SQLite 元数据、WAL、SSTable 和删除/GC 状态。
全局账户与逐库权限统一存放在 `accounts/`。HTTP/TCP 请求必须显式选择 Database。

也可以使用封装脚本：

```bash
./scripts/eegdb.sh build
./scripts/eegdb.sh run server
./scripts/eegdb.sh package
```

从 codec 仓库构建可选的 Python read codec，用于本地解压：

```bash
git clone https://github.com/eegdb/eegdb-codec.git
cd eegdb-codec
make codec-wheel
python -m pip install dist/python/eegdb_codec-*.whl
```

## 导入 EDF/BDF 文件

CLI 导入：

```bash
./bin/eegdb import /path/to/recording.edf --config eegdb.yaml
```

HTTP 导入：

```bash
curl -X POST https://localhost:8080/api/v1/databases/default/import/edf \
  -F "file=@/path/to/recording.edf" \
  -F "lab=NeuroLab" \
  -F "paradigm=RestingState"
```

服务端会自动分配 `study_id`，并在响应中返回。

## 查询数据

按采样点索引查询单通道：

```bash
curl "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/channels/0/data?idx_start=0&idx_end=1024"
```

返回微伏物理值：

```bash
curl "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/channels/0/data?idx_start=0&idx_end=1024&physical=1"
```

查询时降采样：

```bash
curl "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/channels/0/data?downsample=8&method=mean"
```

多通道查询：

```bash
curl "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/channels/data?ids=0,1,2&idx_start=0&idx_end=1024"
```

查询时重参考：

```bash
# 通道 0 减去参考通道 1
curl "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/channels/0/data?idx_start=0&idx_end=1024&reference=1"

# 通道 0 减去通道 1 和 2 的平均参考
curl "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/channels/0/data?idx_start=0&idx_end=1024&reference=1,2"
```

查询事件：

```bash
curl "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/events?start=0&end=10000000"
```

导出 EDF：

```bash
curl -X POST https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/export \
  -o exported.edf
```

## 写入实时数据

创建 Study：

```bash
curl -X POST https://localhost:8080/api/v1/databases/default/studies \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Realtime EEG",
    "attributes": {"lab": "NeuroLab", "paradigm": "monitoring"},
    "channels": [
      {
        "channel_id": 0,
        "label": "Cz",
        "type": "EEG",
        "unit": "uV",
        "data_type": 1,
        "sample_rate": 256,
        "physical_min": -500,
        "physical_max": 500,
        "digital_min": -32768,
        "digital_max": 32767
      }
    ]
  }'
```

批量写入采样点：

```bash
curl -X POST "https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/batch?channel=0" \
  -H "Content-Type: application/json" \
  -d '{"start_index":0,"values":[10,11,12,13,14]}'
```

将内存数据 flush 到磁盘：

```bash
curl -X POST https://localhost:8080/api/v1/databases/default/studies/STUDY_ID/flush
```

高吞吐写入建议使用 [docs/TCP_UPLOAD.md](docs/TCP_UPLOAD.md) 中的 TCP 协议。Python uploader 可以在本地读取 EDF/FIF，并将转换后的通道数据上传到服务端。

## Python 工具

Python 客户端现在收敛到了同级仓库
[eegdb_client_py](https://github.com/eegdb/eegdb_client_py)，其中包含：

- `eegdb_client/`：桌面 GUI 和 TCP 上传/下载 CLI
- `examples/http_api_demo.py`：HTTP client helper，支持上传、查询、下载、NumPy 转换和 EDF 重建
- `examples/pytorch_chunk_dataset.py`：PyTorch 滑窗数据集示例

克隆 Python 客户端仓库并按其 README 安装可选依赖：

```bash
git clone https://github.com/eegdb/eegdb_client_py.git
cd eegdb_client_py
python -m venv .venv
source .venv/bin/activate
pip install -r requirements.txt
```

PyTorch 用户可以参考 [pytorch_chunk_dataset.py](https://github.com/eegdb/eegdb_client_py/blob/main/examples/pytorch_chunk_dataset.py)。

单独克隆 Python 客户端仓库并按其 README 安装依赖后，可通过 TCP 下载并写出本地科研格式：

```bash
python -m eegdb_client --host 127.0.0.1 download STUDY_ID \
  --format npz \
  --local-decode \
  --codec lz4 \
  -o subject01.npz
```

`--local-decode` 会通过 TCP 下载压缩 batch，并在 Python 本地调用 `eegdb-codec` native read codec 解压。输出格式支持 `edf`、`bdf`、`fif` 和 `npz`。

## 配置

复制 [config.example.yaml](config.example.yaml) 为 `eegdb.yaml`。主要配置段：

| 配置段 | 用途 |
|--------|------|
| `server` | HTTP/TCP 端口、超时、IP allowlist |
| `storage` | 数据目录、MemTable、block 大小、flush、compaction、codec |
| `query` | HTTP 查询样本数限制、并发限制、请求超时 |
| `gc` | 存储 GC 周期、grace period、retention days |
| `cold_storage` | local 或 S3 兼容的 L2+ SSTable offload |
| `auth` | 默认开启的账户认证与短期 token 有效期 |
| `cluster` | Snowflake node ID，用于生成 study/job ID |
| `logging` | text/JSON 日志和性能日志阈值 |

运行时调整日志，无需重启：

```bash
curl -X PUT https://localhost:8080/api/v1/process/admin/logging \
  -H "Content-Type: application/json" \
  -d '{"level":"debug","perf_enabled":true,"perf_verbose":true}'
```

## 认证

认证默认开启。仅在开发环境需要关闭时，可设置：

```yaml
auth:
  enabled: false
```

关闭认证只开放开发环境下的数据库数据接口。账户登录、账户管理、metrics、运行时日志和 pprof 均返回 `503`，匿名调用者不会获得进程管理权限。

配置 `server.tls_cert_file` 和 `server.tls_key_file` 后，首次交互式启动会主动提示设置全局管理员用户名、密码和确认密码。非交互部署可在启动前执行一次性引导命令，密码只从 stdin 读取：

```bash
printf '%s\n' 'change-this-admin-password' | ./bin/eegdb user create ADMIN_NAME --password-stdin --config eegdb.yaml
```

用户身份全局唯一。`admin` 可访问所有数据库以及进程/账户管理接口；普通用户通过授权表分别获得每个数据库的 `read` 或 `write` 权限，没有授权即不能访问。

服务启动后，由初始管理员通过需要管理员 token 的 `/api/v1/admin/users` 接口创建普通用户并管理逐库权限，完整示例见 [API.md](API.md)。

客户端通过全局 HTTPS `/api/v1/auth/login` 提交账户密码并取得短期 token，HTTP 使用 `Authorization: Bearer <access_token>`；TCP 客户端先经 HTTPS 登录，再在 TLS 连接的 `AuthRequest` 中提交 token。每次登录都会创建可独立撤销的服务端会话。token 默认 15 分钟、最长 24 小时；注销、单会话撤销、账户禁用、密码修改、签名密钥轮换、数据库授权变更或撤销都会立即影响相应访问。登录请求受大小、并发和失败频率限制，账户目录仅允许服务账户访问。迁移步骤见 [认证迁移说明](docs/AUTH_MIGRATION.md)。

```bash
ACCESS_TOKEN=$(curl --fail --cacert ./tls.crt https://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"change-this-admin-password"}' | jq -r .access_token)
```

## 运维

健康检查、metrics 和巡检：

```bash
curl https://localhost:8080/health
curl --cacert ./tls.crt https://localhost:8080/metrics -H "Authorization: Bearer $ACCESS_TOKEN"
./bin/eegdb check --config eegdb.yaml
curl --cacert ./tls.crt "https://localhost:8080/api/v1/databases/default/admin/check?async=1&quick=1"
curl --cacert ./tls.crt -X POST "https://localhost:8080/api/v1/databases/default/admin/jobs" \
  -H "Content-Type: application/json" \
  -d '{"type":"quality_scan","study_id":"STUDY_ID","detector_options":{"window_samples":512}}'
```

手动 compaction：

```bash
curl --cacert ./tls.crt -X POST "https://localhost:8080/api/v1/databases/default/admin/compact?study_id=STUDY_ID"
```

备份与恢复：

```bash
./bin/eegdb backup ./backup-20260701 --config eegdb.yaml
./bin/eegdb restore ./backup-20260701 --config restored.yaml
```

恢复目标目录必须为空。

## 作为 Go 库使用

```go
package main

import (
    "context"
    "log"

    storage "github.com/eegdb/eegdb-storage"
)

func main() {
    ctx := context.Background()
    store, err := storage.Open("./recording-db")
    if err != nil {
        log.Fatal(err)
    }
    defer store.Close()

    study, err := store.ImportEDF(ctx, "/path/to/recording.edf", storage.StudyAttrs{
        Lab: "NeuroLab", Paradigm: "RestingState",
    })
    if err != nil {
        log.Fatal(err)
    }
    samples, err := store.ReadInt16ByIndex(ctx, study.StudyID, 0, 0, 1024)
    if err != nil {
        log.Fatal(err)
    }
    log.Printf("read %d samples", len(samples))
}
```

## 架构概览

```text
Study metadata + attributes + channel definitions
    ├── SQLite metadata store and secondary indexes
    ├── MemTable + WAL for live writes
    └── SSTable files (.edb)
        ├── file header
        ├── channel directory
        ├── compressed data blocks
        ├── block/channel indexes
        ├── bloom filters
        └── footer
```

冷分层 SSTable 可以 offload 到本地目录或 S3 兼容对象存储，并在读取时拉回本地缓存。

## 仓库结构

```text
cmd/eegdb/                      CLI 和服务端入口
cmd/compare-compression/        EDF 压缩对比工具
cmd/compare-lossy/              有损压缩对比工具
cmd/inspect-edb/                只读 EDB 检查工具
cmd/gentestfixtures/            EDF/BDF 测试数据生成器
docs/                           Swagger/OpenAPI 与架构文档
internal/application/           与传输协议无关的用例和 DTO
internal/bootstrap/             服务端依赖组装
internal/transport/httpapi/     HTTP API、中间件、指标和鉴权 handler
internal/transport/tcpapi/      TCP 二进制协议服务端
internal/testutil/              服务端测试辅助工具和 fixture
pkg/accountstore/               全局账户持久化
pkg/audit/                      服务端与账户审计词汇
pkg/auth/                       账户、密码哈希、会话和权限
pkg/config/                     服务端配置与校验
pkg/ipallow/                    网络允许列表解析
pkg/logging/                    进程日志和输出生命周期
pkg/requestctx/                 请求关联信息
pkg/server/                     数据库目录和服务端生命周期
github.com/eegdb/eegdb-storage  嵌入式 Store API 和服务端集成 facade
github.com/eegdb/eegdb-codec    信号、事件、block、有损、FLAC/WavPack codec
../eegdb_client_py/             Python GUI/CLI、HTTP 示例和 PyTorch 示例
scripts/                        构建、打包、vendor 和 E2E 脚本
testdata/                       生成或示例测试 fixture
```

## 开发

```bash
make test          # 生成 fixture 后运行全部 Go 测试
make test-race     # race detector
make bench         # compression / SSTable / DB benchmark
make coverage      # coverage.out 和 coverage.html
make fmt
make vet
```

端到端 uploader 测试：

```bash
make e2e-uploader
make e2e-uploader-edf
make e2e-uploader-fif
```

重新生成 Swagger 文档：

```bash
make swagger
```

## 文档

- [API.md](API.md)：HTTP/TCP API、认证和示例
- [DESIGN.md](DESIGN.md)：架构与设计说明
- [TESTING.md](TESTING.md)：测试策略
- [docs/TCP_UPLOAD.md](docs/TCP_UPLOAD.md)：TCP 上传协议
- [docs/EDF_COMPRESSION_BENCHMARK.md](docs/EDF_COMPRESSION_BENCHMARK.md)：压缩 benchmark 记录
- [docs/ROADMAP.md](docs/ROADMAP.md)：剩余路线图
