# EEGDB API 接口文档

## 概述

EEGDB 提供 HTTP REST API 用于管理 EEG 研究数据（Study），支持 EDF 文件的导入导出、通道数据查询与写入等功能。

默认 HTTPS 服务地址：`https://localhost:8080`

从 [服务端快速开始](../README.md#快速开始) 构建服务器、生成 TLS 证书并创建全局管理员。下文示例使用该证书、端口和默认数据库。

`server.allowed_ips` 可限制允许访问的客户端 IP（CIDR 或单 IP）；留空表示不限制，对 HTTP 与 TCP 均生效。

---

## 通用规范

- 请求/响应格式：JSON（默认），部分接口支持 Protobuf 二进制格式
- Content-Type: `application/json` 或 `application/protobuf`
- 时间单位：微秒（us），除非另有说明
- 采样点索引：从 0 开始的 uint64

### 认证（默认开启）

认证默认开启。先配置 HTTPS/TCP 共用的证书和短期 token 有效期。首次交互式启动会提示创建初始管理员；非交互部署可预先执行只能成功一次的本地引导命令：

```yaml
server:
  tls_cert_file: ./tls.crt
  tls_key_file: ./tls.key
auth:
  enabled: true
  access_token_ttl: 15m
```

`access_token_ttl` 最大为 `24h`。认证关闭时数据库数据接口可用于开发，但登录、账户管理、metrics、运行时日志和 pprof 返回 `503`，不会授予匿名进程管理权限。

```bash
printf '%s\n' 'change-this-admin-password' | eegdb user create ADMIN_NAME --password-stdin --config eegdb.yaml
```

密码使用 Argon2id 保存，只允许通过 HTTPS 登录接口提交。登录返回的访问 token 是短期 Bearer 凭据；账户禁用后已有 token 立即失效。

权限语义：

- `read`：普通用户在指定数据库上的只读授权。
- `write`：普通用户在指定数据库上的读写授权。
- `admin`：全局管理员，可访问所有数据库和全部进程/账户管理接口。

普通用户没有数据库授权时不能访问该数据库。同一用户可以在不同数据库分别拥有
`read`、`write` 或无权限。授权每次请求动态查询，因此修改和撤销立即影响已有 token。

**HTTP**

全局账户登录：

```bash
ACCESS_TOKEN=$(curl --fail --cacert ./tls.crt https://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"change-this-admin-password"}' | jq -r .access_token)
curl --cacert ./tls.crt https://localhost:8080/api/v1/databases/default/studies \
  -H "Authorization: Bearer $ACCESS_TOKEN"
```

账户管理和进程级接口使用同一个全局 token：

```text
POST   /api/v1/auth/login
POST   /api/v1/auth/logout
PUT    /api/v1/account/password
GET    /api/v1/admin/users
POST   /api/v1/admin/users
DELETE /api/v1/admin/users/{userID}
POST   /api/v1/admin/users/{userID}/enable
PUT    /api/v1/admin/users/{userID}/password
PUT    /api/v1/admin/users/{userID}/role
GET    /api/v1/admin/users/{userID}/sessions
DELETE /api/v1/admin/sessions/{sessionID}
PUT    /api/v1/admin/users/{userID}/permissions/{databaseID}
DELETE /api/v1/admin/users/{userID}/permissions/{databaseID}
POST   /api/v1/admin/auth/rotate-signing-key
GET    /api/v1/process/admin/logging
GET    /api/v1/process/admin/debug/pprof/
GET    /metrics
```

用户身份和 token 是全局的，普通用户权限按数据库配置；只有 `admin` 可访问 metrics、日志、pprof 和账户管理接口。

创建普通用户并配置逐库权限：

```bash
USER_ID=$(curl --fail --cacert ./tls.crt https://localhost:8080/api/v1/admin/users \
  -H "Authorization: Bearer $ACCESS_TOKEN" -H 'Content-Type: application/json' \
  -d '{"username":"analyst","password":"change-this-user-password","is_admin":false}' | jq -r .id)
curl --fail --cacert ./tls.crt -X PUT \
  "https://localhost:8080/api/v1/admin/users/$USER_ID/permissions/default" \
  -H "Authorization: Bearer $ACCESS_TOKEN" -H 'Content-Type: application/json' \
  -d '{"permission":"read"}'
```

账户自行修改密码时必须提交当前密码；管理员可重置密码、恢复已禁用账户。改密或重置会立即使该账户的旧 token 失效：

```bash
curl --fail --cacert ./tls.crt -X PUT https://localhost:8080/api/v1/account/password \
  -H "Authorization: Bearer $USER_TOKEN" -H 'Content-Type: application/json' \
  -d '{"current_password":"old-password","new_password":"new-secure-password"}'

curl --fail --cacert ./tls.crt -X PUT \
  "https://localhost:8080/api/v1/admin/users/$USER_ID/password" \
  -H "Authorization: Bearer $ACCESS_TOKEN" -H 'Content-Type: application/json' \
  -d '{"password":"replacement-password"}'
curl --fail --cacert ./tls.crt -X POST \
  "https://localhost:8080/api/v1/admin/users/$USER_ID/enable" \
  -H "Authorization: Bearer $ACCESS_TOKEN"
```

紧急情况下，管理员可轮换签名密钥，使当前服务签发的所有 token 立即失效；调用成功后管理员也必须重新登录：

```bash
curl --fail --cacert ./tls.crt -X POST \
  https://localhost:8080/api/v1/admin/auth/rotate-signing-key \
  -H "Authorization: Bearer $ACCESS_TOKEN"
```

登录和账户 JSON 请求体上限为 8 KiB。登录最多并发执行 4 次 Argon2id 校验；同一来源 IP 或同一“来源 IP + 用户名”组合一分钟内连续失败 5 次后返回 `429`，不会由其他来源锁定目标用户名。

每次登录创建独立服务端会话。`POST /api/v1/auth/logout` 只撤销当前会话；管理员可通过用户会话列表取得 session ID，并用 `DELETE /api/v1/admin/sessions/{sessionID}` 精确撤销。`PUT /api/v1/admin/users/{userID}/role` 必须使用 `{"is_admin":true|false}` 升降级账户，变更后该账户旧 token 立即失效，系统拒绝降级最后一个有效管理员。提升为管理员时会清除原逐库授权；以后再次降级需显式重新授权。

**TCP**

TCP 仅支持 Protobuf v1，完整帧为：

```text
[Magic:"EDB":3][Length:uint32-le][Envelope:protobuf][CRC32C:uint32-le]
```

1. 客户端发送 `Envelope.handshake_request`。
2. 服务端返回包含 `auth_required` 的 `handshake_response`。
3. 客户端通过全局 HTTPS 登录取得 token，再在 TLS TCP 连接中发送 `AuthRequest.access_token`。
4. 服务端返回 `auth_response`，之后所有请求和响应通过 `request_id` 关联。

协议源为 `proto/eegdb/v1/protocol.proto`。Magic、Length、CRC 或 Protobuf
解析错误不会关闭已认证连接；服务端返回错误后重新搜索 `EDB` Magic。
详见 `docs/TCP_PROTOBUF_V1.md`。

---

### 旧账户升级

旧 API token、HTTP nonce/proof、TCP challenge-response 和 `eegdb token` 命令已移除。升级前停止旧服务并备份整个 `storage.data_dir`，配置 TLS，然后按上文初始化管理员。使用管理员账户 API 重建所需的全局账户，并恢复每个数据库的 read/write 授权。客户端通过全局 HTTPS 登录重新取得 token，再连接 TLS TCP。

原 `process/` 账户目录会迁移到 `accounts/`。原管理员继续作为全局管理员，原 read/write 账户转为尚无数据库授权的普通用户。旧数据库中的 `users`、`auth_settings`、`api_tokens` 表停止使用，其中的账户需由管理员通过 API 重建。完成备份并确认迁移后，可在维护窗口清理这些历史表。

升级前签发的 token 失效。账户库目录权限为 `0700`，SQLite 主文件、WAL 和共享内存文件权限为 `0600`，账户库启用外键校验。当前会话、密码和授权管理见上文认证接口。

## 数据类型定义

### DataType 编码

| 值 | 名称 | 说明 |
|---|---|---|
| `0x01` | `ADC_RAW_INT16` | 16位有符号整数 |
| `0x02` | `ADC_RAW_INT24` | 24位有符号整数（存于int32） |
| `0x03` | `FLOAT32` | 32位浮点数 |
| `0x04` | `FLOAT64` | 64位浮点数 |
| `0x05` | `INT64` | 64位有符号整数 |
| `0xFF` | `EVENT` | 事件类型 |

### ChannelDef（通道定义）

```json
{
  "label": "Fp1",
  "type": "EEG",
  "unit": "uV",
  "channel_id": 0,
  "data_type": 1,
  "sample_rate": 256.0,
  "physical_min": -32768.0,
  "physical_max": 32767.0,
  "digital_min": -32768,
  "digital_max": 32767,
  "scale_factor": 1.0,
  "offset": 0.0,
  "transducer": "AgAgCl electrode",
  "prefilter": "HP:0.1Hz LP:100Hz"
}
```

### StudyAttrs（研究属性）

```json
{
  "lab": "Lab Name",
  "pi": "Principal Investigator",
  "device_type": "Device Model",
  "device_serial": "SN12345",
  "sampling_rate": "256",
  "paradigm": "Resting State",
  "population": "Healthy",
  "condition": "Eyes Closed",
  "session": "Session 1",
  "ethics_approval": "IRB-2024-001",
  "custom": {
    "key1": "value1"
  }
}
```

### Study（研究对象）

```json
{
  "study_id": "1792181234567892992",
  "name": "Study 001",
  "created_at": "2024-01-01T00:00:00Z",
  "attributes": { ... },
  "start_index": 0,
  "end_index": 100000,
  "num_samples": 100000,
  "subject_id": "",
  "patient_id": "",
  "channels": [ ... ],
  "sstable_files": [ ... ]
}
```

---

## API 接口列表

逐库接口的路径参数 `{databaseID}` 必须替换为实际数据库名，例如 `default`。

### 1. 健康检查

```
GET /health
```

**响应：**
```json
{"status": "ok"}
```

---

### 2. 数据库统计

```
GET /api/v1/databases/{databaseID}/stats
```

**响应：**
```json
{
  "db": {
    "studies": 10,
    "index_stats": { ... },
    "data_dir": "./data"
  },
  "memtable": {
    "study_count": 2,
    "sizes": {
      "study-001": 1048576
    }
  }
}
```

---

### 3. Prometheus 指标

```
GET /metrics
```

返回 Prometheus text format，包含 Study 数、活跃 MemTable 数、各 Study MemTable 字节数、HTTP 查询样本上限、查询并发上限、SSTable 引用数等基础指标。

---

### 4. 运行时日志配置（Debug / 性能）

无需重启即可调整日志，便于线上排查。

```
GET  /api/v1/process/admin/logging
PUT  /api/v1/process/admin/logging
PATCH /api/v1/process/admin/logging
```

**GET 响应示例：**
```json
{
  "level": "info",
  "debug_enabled": false,
  "perf_enabled": true,
  "perf_verbose": false,
  "slow_threshold_ms": 100
}
```

| 字段 | 说明 |
|------|------|
| `level` | 全局级别：`debug` / `info` / `warn` / `error` |
| `debug_enabled` | 只读，等价于 `level=debug` |
| `perf_enabled` | 是否记录 `category=perf` 性能日志 |
| `perf_verbose` | 为 `true` 时记录每次操作耗时；为 `false` 时仅记录超过阈值的慢操作 |
| `slow_threshold_ms` | 慢操作阈值（毫秒），超时记为 `slow` 并用 Warn |

**PUT 请求体（字段均可选，未传则保持原值）：**
```json
{
  "level": "debug",
  "perf_enabled": true,
  "perf_verbose": true,
  "slow_threshold_ms": 50
}
```

**运行时 API 覆盖：** 启动后可通过 `PUT /api/v1/process/admin/logging` 调整整个进程的日志与性能设置（重启后恢复为 YAML 中的值）。启用鉴权时，使用全局管理员凭据。

**典型线上排查：**
```bash
# 只看慢请求 / 慢操作
curl --fail --cacert ./tls.crt -X PUT https://localhost:8080/api/v1/process/admin/logging \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"perf_enabled":true,"perf_verbose":false,"slow_threshold_ms":200}'

# 打开完整 Debug + 全量性能日志
curl --fail --cacert ./tls.crt -X PUT https://localhost:8080/api/v1/process/admin/logging \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"level":"debug","perf_enabled":true,"perf_verbose":true}'

# 恢复安静模式
curl --fail --cacert ./tls.crt -X PUT https://localhost:8080/api/v1/process/admin/logging \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"level":"info","perf_enabled":true,"perf_verbose":false}'
```

---

### 5. 数据完整性检查

```
GET /api/v1/databases/{databaseID}/admin/check
```

执行只读巡检：检查 Study 元数据引用的 SSTable 是否存在且可打开，报告本地缺失、不可读、remote-only 和孤儿 `.edb` 文件。可加 `?quick=1` 只做元数据/文件存在性检查，不打开 SSTable。正常返回 `200`；发现 error 级问题时返回 `409`，响应体仍包含完整检查结果。

大库建议使用异步模式：

```
GET /api/v1/databases/{databaseID}/admin/check?async=1&quick=1
GET /api/v1/databases/{databaseID}/admin/check/jobs/{job_id}
```

---

### 6. 研究管理

#### 6.1 创建研究

```
POST /api/v1/databases/{databaseID}/studies
Content-Type: application/json
```

**请求体：**（不要包含 `study_id`，传了会返回 `400`）

```json
{
  "name": "Resting State EEG",
  "attributes": {
    "lab": "NeuroLab",
    "paradigm": "Resting State"
  },
  "channels": [
    {
      "label": "Fp1",
      "type": "EEG",
      "unit": "uV",
      "channel_id": 0,
      "data_type": 1,
      "sample_rate": 256.0,
      "physical_min": -32768.0,
      "physical_max": 32767.0,
      "digital_min": -32768,
      "digital_max": 32767,
      "scale_factor": 1.0,
      "offset": 0.0,
      "transducer": "",
      "prefilter": ""
    }
  ]
}
```

**响应：** `201 Created`，返回完整 Study 对象

---

#### 6.2 列出所有研究

```
GET /api/v1/databases/{databaseID}/studies
```

**响应：**
```json
{
  "study_ids": ["study-001", "study-002"],
  "count": 2
}
```

---

#### 6.3 获取研究详情

```
GET /api/v1/databases/{databaseID}/studies/{id}
```

**响应：** `200 OK`，返回完整 Study 对象

---

#### 6.4 更新研究

```
PATCH /api/v1/databases/{databaseID}/studies/{id}
Content-Type: application/json
```

**请求体：** 可更新名称和属性。通道定义在创建时确定。

```json
{
  "name": "Updated Name",
  "attributes": {
    "lab": "New Lab"
  }
}
```

**响应：** `200 OK`，返回更新后的 Study 对象

---

#### 6.5 删除研究

```
DELETE /api/v1/databases/{databaseID}/studies/{id}
```

**响应：**
```json
{"status": "deleted"}
```

---

#### 6.6 搜索研究

```
GET /api/v1/databases/{databaseID}/studies/search?lab=NeuroLab&paradigm=Resting%20State
```

**查询参数：** 任意属性键值对（至少提供一个）

**响应：**
```json
{
  "studies": [ ... ],
  "count": 1
}
```

---

### 7. EDF/BDF 导出

文件解析和上传由 Python client 完成：客户端读取 EDF/BDF 等源文件，通过 TCP 创建 Study、写入样本批次和事件，最后 Flush。服务端不提供原始 EDF/BDF 文件导入接口。

服务端保留导出接口：

```text
POST /api/v1/databases/{databaseID}/studies/{id}/export
```

响应为 `application/octet-stream`，下载 EDF/BDF 文件。该接口要求 Study 带有存储层记录的 `source_file_format`，例如通过 `eegdb-storage` 的 EDF/BDF 导入创建的 Study。对由客户端上传的 Study，使用 `eegdb-client download` 按通道读取并生成目标文件。

---

### 8. 通道数据操作

#### 8.1 查询通道数据

```
GET /api/v1/databases/{databaseID}/studies/{id}/channels/{ch}/data
```

**查询参数（三选一）：**

| 参数 | 类型 | 说明 |
|---|---|---|
| `start`, `end` | int64 | 时间范围（微秒） |
| `idx_start`, `idx_end` | uint64 | 采样点索引范围 |
| `reference` / `ref` | string | 查询时重参考；如 `reference=1` 或 `reference=1,2`，返回目标通道物理值减去参考通道物理值均值 |
| （无） | - | 返回该通道全部数据 |

**响应：**
```json
{
  "study_id": "study-001",
  "channel_id": 0,
  "sample_count": 2560,
  "samples": [10, 20, 30, ...]
}
```

**重参考响应示例：**
```json
{
  "study_id": "study-001",
  "channel_id": 0,
  "sample_count": 2560,
  "data_type": "rereferenced",
  "unit": "uV",
  "references": [1, 2],
  "samples": [12.3, 13.1, 11.8]
}
```

重参考目前支持 int16 EEG 通道；计算在查询时完成，不修改原始存储数据。

---

#### 8.2 写入单个采样点

```
POST /api/v1/databases/{databaseID}/studies/{id}/channels/{ch}/data
Content-Type: application/json
```

**请求体（JSON）：**
```json
{
  "sample_index": 0,
  "value": 42
}
```

- `sample_index`: 采样点索引，`0` 表示自动分配下一个可用索引
- `value`: int16 采样值

**请求体（Protobuf）：**

使用 `proto/eegdb/v1/protocol.proto` 生成的 `WriteSampleRequest`。
URL 中的 study/channel 是 HTTP 路由的权威值。

Content-Type: `application/protobuf`

Protobuf 请求对应 `WriteSampleResponse`；JSON 请求对应：
```json
{"status": "ok"}
```

---

#### 8.3 批量写入采样点

```
POST /api/v1/databases/{databaseID}/studies/{id}/batch?channel={ch_id}
Content-Type: application/json
```

**请求体（唯一模式）：**
```json
{
  "start_index": 0,
  "values": [10, 20, 30, 40, 50]
}
```

**Protobuf 格式：**

Content-Type: `application/protobuf`

使用 `proto/eegdb/v1/protocol.proto` 生成的 `WriteBatchRequest`：
```protobuf
message WriteBatchRequest {
  string study_id = 1;       // HTTP 模式忽略，使用 URL study id
  uint32 channel_id = 2;     // HTTP 模式忽略，使用 query channel
  DataType data_type = 3;
  uint64 start_index = 4;
  uint32 sample_count = 5;
  bytes samples_le = 6;      // 对应数据类型的小端序连续采样值
}
```

Protobuf 请求对应 `WriteBatchResponse`；JSON 请求对应：
```json
{
  "status": "ok",
  "written": 5
}
```

---

#### 8.4 刷新 MemTable

```
POST /api/v1/databases/{databaseID}/studies/{id}/flush
```

将内存中的数据刷新到 SSTable 持久化存储。

**响应：**
```json
{"status": "flushed"}
```

---

## Protobuf 二进制格式详解

### WriteSampleRequest

```
+---------------+-------------+
| sample_index  |    value    |
|   8 bytes     |   4 bytes   |
|  uint64 LE    |  int32 LE   |
+---------------+-------------+
Total: 12 bytes
```

### WriteSampleResponse

```
+-----------+----------------+
| statusLen |  statusBytes   |
|  4 bytes  |    N bytes     |
| uint32 LE |     UTF-8      |
+-----------+----------------+
```

### WriteBatchRequest（二进制编码）

```
+----------------+-----------+------------+--------------------------+
|  start_index   | data_type | arrayCount |  arrays...               |
|   8 bytes      |  1 byte   |  1 byte    |  variable                |
|   uint64 LE    |  uint8    |  uint8     |                          |
+----------------+-----------+------------+--------------------------+

数组格式（每个数组）：
+-----------+-----------+----------------+
| arrayType | arrayLen  |    data...     |
|  1 byte   |  4 bytes  |   variable     |
|  uint8    | uint32 LE |                |
+-----------+-----------+----------------+
```

arrayType 对应 DataType：
- `0x01` → int16_data（每个 2 字节）
- `0x02` → int24_data（每个 4 字节）
- `0x03` → float_data（每个 4 字节）
- `0x04` → double_data（每个 8 字节）
- `0x05` → int64_data（每个 8 字节）

### WriteBatchResponse

```
+-----------+----------------+-----------+
| statusLen |  statusBytes   |  written  |
|  4 bytes  |    N bytes     |  4 bytes  |
| uint32 LE |     UTF-8      | int32 LE  |
+-----------+----------------+-----------+
```

---

## 错误响应

所有错误返回 JSON 格式：

```json
{"error": "错误描述信息"}
```

常见 HTTP 状态码：

| 状态码 | 含义 |
|---|---|
| `400` | 请求参数错误 |
| `404` | 研究不存在 |
| `405` | HTTP 方法不允许 |
| `409` | 资源冲突（如研究已存在） |
| `500` | 服务器内部错误 |

---

## 完整使用示例

以下示例使用 [快速开始](../README.md#快速开始) 取得的 `ACCESS_TOKEN` 和本地证书。查询需要逐库读权限，创建、写入和 flush 需要逐库写权限。

```bash
DB_API=https://localhost:8080/api/v1/databases/default
eegdb_api() {
  curl --fail --silent --show-error --cacert ./tls.crt \
    -H "Authorization: Bearer $ACCESS_TOKEN" "$@"
}
```

### 查询已上传的 EDF

把 `STUDY_ID` 设为上传输出的 Study ID。索引查询使用半开区间 `[100, 200)`。

```bash
eegdb_api "$DB_API/studies/$STUDY_ID"
eegdb_api "$DB_API/studies/$STUDY_ID/channels/0/data?idx_start=100&idx_end=200"
```

使用 [Python 客户端 CLI](https://github.com/eegdb/eegdb_client_py#cli) 的 `download "$STUDY_ID" -o exported.edf` 导出此流程上传的记录。服务端直接导出适用的记录见 [EDF/BDF 导出](#7-edfbdf-导出)。

### 创建 Study 并写入样本

```bash
STUDY_ID=$(eegdb_api -X POST "$DB_API/studies" \
  -H 'Content-Type: application/json' \
  -d '{
    "name": "Real-time Recording",
    "channels": [
      {
        "label": "Cz",
        "type": "EEG",
        "unit": "uV",
        "channel_id": 0,
        "data_type": 1,
        "sample_rate": 256.0,
        "physical_min": -32768.0,
        "physical_max": 32767.0,
        "digital_min": -32768,
        "digital_max": 32767,
        "scale_factor": 1.0,
        "offset": 0.0
      }
    ]
  }' | jq -er .study_id)

# 批量写入数据
eegdb_api -X POST "$DB_API/studies/$STUDY_ID/batch?channel=0" \
  -H "Content-Type: application/json" \
  -d '{
    "start_index": 0,
    "values": [100, 101, 102, 103, 104]
  }'

# 刷新到磁盘并读取刚写入的样本
eegdb_api -X POST "$DB_API/studies/$STUDY_ID/flush"
eegdb_api "$DB_API/studies/$STUDY_ID/channels/0/data?idx_start=0&idx_end=5"
```
