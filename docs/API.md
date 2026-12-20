<a id="eegdb-api-接口文档"></a>

# EEGDB API 接口文档 / EEGDB API interface document

<a id="概述"></a>

## 概述 / Overview

EEGDB HTTP REST API 支持 Study 管理、通道数据查询和样本写入。

The EEGDB HTTP REST API supports study management, channel queries and sample writes.

HTTP 默认关闭。启用 `server.http_enabled` 后，默认地址为 `https://localhost:8080`

HTTP is disabled by default. Enable `server.http_enabled` to use `https://localhost:8080`

从 [服务端快速开始](../README.md#快速开始) 构建服务器、生成 TLS 证书并创建全局管理员。下文示例使用该证书、端口和默认数据库。

Builds a server from [服务端快速开始](../README.md#快速开始), generates TLS certificates and creates global administrators. The following examples use this certificate, port and default database.

`server.allowed_ips` 可限制允许访问的客户端 IP（CIDR 或单 IP）；留空表示不限制，对 HTTP 与 TCP 均生效。

`server.allowed_ips` can limit access to the client IP (CIDR or single IP); leave empty means unlimited and is effective for both HTTP and TCP.

---

<a id="通用规范"></a>

## 通用规范 / General norms

- 请求/响应格式：JSON（默认），部分接口支持 Protobuf 二进制格式<br>Request/response format: JSON (default), partial interface supports Protobuf binary format
- Content-Type: `application/json` 或 `application/protobuf`<br>Content-Type: `application/json` or `application/protobuf`
- 时间单位：微秒（us），除非另有说明<br>Time unit: microseconds (us), unless otherwise specified
- 采样点索引：从 0 开始的 uint64<br>Sample Point Index: uint64 from 0

<a id="认证默认开启"></a>

### 认证（默认开启） / Authentication (default open)

认证默认开启。HTTPS 和 TCP 默认共用自动生成的证书。参见 [TLS 部署](TLS.md)。首次交互式启动时，服务端提示创建初始管理员。非交互部署可以使用下方的一次性引导命令。

Authentication is enabled by default. HTTPS and TCP share an automatically generated certificate by default. See [TLS deployment](TLS.md). The server prompts for an initial administrator on the first interactive start. For unattended deployment, use the one-time bootstrap command below.

```yaml
auth:
  enabled: true
  session_idle_timeout: 0s
```

`session_idle_timeout` 默认为 `0s`。零或负值关闭空闲超时，正值启用超时，可超过 24 小时。关闭时，登录响应中的 `expires_at` 对应 UTC 9999-12-31 23:59:59。每次登录创建独立会话。HTTP 或 TCP 请求通过身份和权限检查后续期，处理期间保持会话有效，完成后重新计算空闲时间。客户端沿用原 token。持续活动的会话没有固定总时长上限。超时达到一分钟时，服务端把续期截止时间向上取整到整秒，合并同一秒内的更新。

`session_idle_timeout` defaults to `0s`. Nonpositive values disable idle expiry (reported as 9999-12-31 23:59:59 UTC in `expires_at`). Positive durations can exceed 24 hours. Each login has its own session. Authorized HTTP and TCP requests keep the session active during processing and restart the idle interval on completion. Clients reuse the same token. Active sessions have no fixed lifetime. For intervals of at least one minute, the server rounds renewed deadlines up to the next second to coalesce updates.

登录响应中的 `expires_at` 是初始空闲截止时间（Unix 秒）。管理员可通过会话列表查询当前期限。升级前签发的 v4 token 保留原到期时间，重新登录后启用滑动续期。旧配置 `access_token_ttl` 仍可用，其值按空闲时长解释。两个配置键只能设置一个。

The login response reports the initial idle deadline in `expires_at` (Unix seconds). Administrators can see the current deadline in the session list. Existing v4 tokens keep their fixed expiry. Sign in again to use sliding sessions. The legacy `access_token_ttl` key is accepted as an idle interval. Set only one of the two keys.

关闭认证后，数据库数据接口可用于开发。登录、账户管理、metrics、运行时日志和 pprof 返回 `503`。

With authentication disabled, database data APIs remain available for development. Login, account administration, metrics, runtime logs and pprof return `503`.

```bash
printf '%s\n' 'change-this-admin-password' | eegdb user create ADMIN_NAME --password-stdin --config eegdb.yaml
```

忘记密码时，先停止所有使用该数据目录的 EEGDB 服务（包括未支持账户锁的旧版本），用服务的系统账户和原配置执行以下命令。将 ADMIN_NAME 换成已有用户名，在终端隐藏输入两次新密码，成功后正常启动服务。

To recover an existing account, stop all EEGDB instances using the data directory, including older builds without locking. Run as the service OS user with the original configuration, enter the new password twice, then restart the service.

```bash
eegdb --config eegdb.yaml user reset-password ADMIN_NAME
```

自动化可加 `--password-stdin`，通过管道传入一行新密码。重置会撤销该账户的旧会话，保留权限和禁用状态。请限制账户目录的写权限，能写入该目录的本机用户可重置管理员密码。

For automation, add `--password-stdin` and pipe one password line. Reset revokes existing sessions and preserves grants and disabled status. Restrict account directory access to trusted operators who may reset administrator credentials.

密码使用 Argon2id 保存，可在 TLS TCP 上通过 Protobuf 登录，也可通过已启用的 HTTPS 接口登录。登录返回的 Bearer token 可用于同一会话的 HTTP 请求和 TCP 握手。禁用账户后，后续请求会被拒绝。

Passwords are stored using Argon2id and submitted over TLS TCP or optional HTTPS. The returned Bearer token authenticates HTTP requests and TCP handshakes for the same session. Disabling the account blocks subsequent requests.

权限语义：

Permission syntax:

- `read`：普通用户在指定数据库上的只读授权。<br>`read`: Read-only permission for ordinary users on specified databases.
- `write`：普通用户在指定数据库上的读写授权。<br>`write`: Read-and-write authorization for ordinary users on specified databases.
- `admin`：全局管理员，可访问所有数据库和全部进程/账户管理接口。<br>`admin`: Global Administrator with access to all databases and all process/account management interfaces.

普通用户没有数据库授权时不能访问该数据库。同一用户可以在不同数据库分别拥有 `read`、`write` 或无权限。授权每次请求动态查询，因此修改和撤销立即影响已有 token。

The same user can have `read`, `write` or no access to the database.

全局账户登录：

**HTTP**

```bash
ACCESS_TOKEN=$(curl --fail --cacert ./data/tls/ca.crt https://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"change-this-admin-password"}' | jq -r .access_token)
curl --cacert ./data/tls/ca.crt https://localhost:8080/api/v1/databases/default/studies \
  -H "Authorization: Bearer $ACCESS_TOKEN"
```

账户管理和进程级接口使用同一个全局 token：

The account management and process level interface uses the same global token:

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

User identity and token are global, with normal user privileges configured by database; only `admin` can access metrics, logs, pprof and account management interfaces.

创建普通用户并配置逐库权限：

Create normal users and configure library-by-pool privileges:

```bash
USER_ID=$(curl --fail --cacert ./data/tls/ca.crt https://localhost:8080/api/v1/admin/users \
  -H "Authorization: Bearer $ACCESS_TOKEN" -H 'Content-Type: application/json' \
  -d '{"username":"analyst","password":"change-this-user-password","is_admin":false}' | jq -r .id)
curl --fail --cacert ./data/tls/ca.crt -X PUT \
  "https://localhost:8080/api/v1/admin/users/$USER_ID/permissions/default" \
  -H "Authorization: Bearer $ACCESS_TOKEN" -H 'Content-Type: application/json' \
  -d '{"permission":"read"}'
```

账户自行修改密码时必须提交当前密码；管理员可重置密码、恢复已禁用账户。改密或重置会立即使该账户的旧 token 失效：

The account must submit the current password when it changes its own password; the administrator can reset the password and restore the disabled account. Reclassify or reset the account immediately invalidates the old token:

```bash
curl --fail --cacert ./data/tls/ca.crt -X PUT https://localhost:8080/api/v1/account/password \
  -H "Authorization: Bearer $USER_TOKEN" -H 'Content-Type: application/json' \
  -d '{"current_password":"old-password","new_password":"new-secure-password"}'

curl --fail --cacert ./data/tls/ca.crt -X PUT \
  "https://localhost:8080/api/v1/admin/users/$USER_ID/password" \
  -H "Authorization: Bearer $ACCESS_TOKEN" -H 'Content-Type: application/json' \
  -d '{"password":"replacement-password"}'
curl --fail --cacert ./data/tls/ca.crt -X POST \
  "https://localhost:8080/api/v1/admin/users/$USER_ID/enable" \
  -H "Authorization: Bearer $ACCESS_TOKEN"
```

紧急情况下，管理员可轮换签名密钥，使当前服务签发的所有 token 立即失效；调用成功后管理员也必须重新登录：

In an emergency, the administrator can rotate the signing key so that all tokens issued by the current service are invalidated immediately; a successful call must also be re-logged in:

```bash
curl --fail --cacert ./data/tls/ca.crt -X POST \
  https://localhost:8080/api/v1/admin/auth/rotate-signing-key \
  -H "Authorization: Bearer $ACCESS_TOKEN"
```

登录和账户 JSON 请求体上限为 8 KiB。登录最多并发执行 4 次 Argon2id 校验；同一来源 IP 或同一“来源 IP + 用户名”组合一分钟内连续失败 5 次后返回 `429`，不会由其他来源锁定目标用户名。

Login and account JSON requests have a maximum limit of 8 KiB. Login is combined with 4 Argon2id verifications; the same source IP or the same source IP+ username failed within one minute 5 times to return `429`, without locking on the target user name from other sources.

每次登录创建独立服务端会话。`POST /api/v1/auth/logout` 只撤销当前会话；管理员可通过用户会话列表取得 session ID，并用 `DELETE /api/v1/admin/sessions/{sessionID}` 精确撤销。`PUT /api/v1/admin/users/{userID}/role` 必须使用 `{"is_admin":true|false}` 升降级账户，变更后该账户旧 token 立即失效，系统拒绝降级最后一个有效管理员。提升为管理员时会清除原逐库授权；以后再次降级需显式重新授权。

`POST /api/v1/auth/logout` cancels only the current session every time you login to create a stand-alone service. The administrator can access the session ID through the user session list and accurately revokes it with `DELETE /api/v1/admin/sessions/{sessionID}`. `PUT /api/v1/admin/users/{userID}/role` must use the `{"is_admin":true|false}` upgraded account, which immediately lapsed after the change of the old token and the system rejects the last valid administrator for downgrading. When promoted as administrator, the original library-by-pool authorization is removed; any subsequent downgrading needs to be explicitly reauthorized.

TCP 仅支持 Protobuf v1，完整帧为：

**TCP**

```text
[Magic:"EDB":3][Length:uint32-le][Envelope:protobuf][CRC32C:uint32-le]
```

1. 客户端发送 `Envelope.handshake_request`。<br>Client sent `Envelope.handshake_request`.
2. 服务端返回包含 `auth_required` 的 `handshake_response`。<br>The service returns `handshake_response`, which contains `auth_required`.
3. 若 `auth_required=true`，在 TLS TCP 连接上发送 `AuthRequest`。填写 `username` 和 `password`，或单独填写 `access_token`。密码登录成功后从 `AuthResponse.access_token` 取得令牌。<br>When authentication is required, send either username and password or an existing token over TLS TCP. Password login returns a reusable token in `AuthResponse.access_token`.
4. 服务端返回 `auth_response`，之后所有请求和响应通过 `request_id` 关联。<br>The service returns `auth_response`, after which all requests and responses are linked through `request_id`.

协议源为 `proto/eegdb/v1/protocol.proto`。Magic、Length、CRC 或 Protobuf 解析错误不会关闭已认证连接；服务端返回错误后重新搜索 `EDB` Magic。 详见 `docs/TCP_PROTOBUF_V1.md`。

The protocol is `proto/eegdb/v1/protocol.proto`. Magic, Length, CRC or Protobuf parsing error does not close a certified connection; the service returns an error and researchs `EDB` Magic. See `docs/TCP_PROTOBUF_V1.md` for more details.

---

### 账户存储 / Account storage

全局账户位于 `storage.data_dir/accounts/`，数据库权限按数据库 ID 管理。账户目录权限为 `0700`，SQLite 主文件、WAL 和共享内存文件权限为 `0600`；账户库启用外键校验。

Global accounts reside in `storage.data_dir/accounts/`. Permissions are assigned by database ID. The account directory uses mode `0700`; the SQLite database, WAL and shared-memory files use mode `0600`. Foreign-key checks are enabled.

<a id="数据类型定义"></a>

## 数据类型定义 / Data type definition

<a id="datatype-编码"></a>

### DataType 编码 / DataType encoding

| 值<br>Value | 名称<br>Name | 说明<br>Annotations |
|---|---|---|
| `0x01` | `ADC_RAW_INT16` | 16位有符号整数<br>Sixteen bits with a symbol integer. |
| `0x02` | `ADC_RAW_INT24` | 24位有符号整数（存于int32）<br>24 bits with symbol integer (stored at in 32) |
| `0x03` | `FLOAT32` | 32位浮点数<br>32-bit floating point |
| `0x04` | `FLOAT64` | 64位浮点数<br>64-bit floating point |
| `0x05` | `INT64` | 64位有符号整数<br>64-bit integer symbol |
| `0xFF` | `EVENT` | 事件类型<br>Event Type |

<a id="channeldef通道定义"></a>

### ChannelDef（通道定义） / ChannelDef (channel definition)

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

<a id="studyattrs研究属性"></a>

### StudyAttrs（研究属性） / StudyAttrs (research properties)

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

<a id="study研究对象"></a>

### Study（研究对象） / Study.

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

<a id="api-接口列表"></a>

## API 接口列表 / API Interface List

逐库接口的路径参数 `{databaseID}` 必须替换为实际数据库名，例如 `default`。

The path parameter for the library-by-pool interface `{databaseID}` must be replaced with a physical database name, such as `default`.

<a id="1-健康检查"></a>

### 1. 健康检查 / Health check-ups

```
GET /health
```

**响应：**

**Response:**
```json
{"status": "ok"}
```

---

<a id="2-数据库统计"></a>

### 2. 数据库统计 / 2. Database statistics

```
GET /api/v1/databases/{databaseID}/stats
```

**响应：**

**Response:**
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

<a id="3-prometheus-指标"></a>

### 3. Prometheus 指标 / 3. Prometheus Indicators

```
GET /metrics
```

返回 Prometheus text format，包含 Study 数、活跃 MemTable 数、各 Study MemTable 字节数、HTTP 查询样本上限、查询并发上限、SSTable 引用数等基础指标。

Returns Prometheus text format, which contains basic indicators such as the number of Study, the number of active MemTables, the number of bytes of each Study MemTable, the maximum size of the HTTP query sample, the upper limit of the search and distribution, and the number of sttable references.

---

### 4. 运行时日志配置（Debug / 性能）

无需重启即可调整日志，便于线上排查。

Adjusts the log without restarting to facilitate line-on-line routing.

```
GET  /api/v1/process/admin/logging
PUT  /api/v1/process/admin/logging
PATCH /api/v1/process/admin/logging
```

**GET 响应示例：**

**GET Response Example:**
```json
{
  "level": "info",
  "debug_enabled": false,
  "perf_enabled": true,
  "perf_verbose": false,
  "slow_threshold_ms": 100
}
```

| 字段<br>Fields | 说明<br>Annotations |
|------|------|
| `level` | 全局级别：`debug` / `info` / `warn` / `error`<br>Global level: `debug` / `info` / `warn` / `error` |
| `debug_enabled` | 只读，等价于 `level=debug`<br>Read-only, equal to `level=debug` |
| `perf_enabled` | 是否记录 `category=perf` 性能日志<br>Record `category=perf` Performance Log |
| `perf_verbose` | 为 `true` 时记录每次操作耗时；为 `false` 时仅记录超过阈值的慢操作<br>Records each operation time-consuming for `true`; only slow operations above the threshold for `false` |
| `slow_threshold_ms` | 慢操作阈值（毫秒），超时记为 `slow` 并用 Warn<br>Slow Operating Threshold (ms), timeout as `slow` and use Warn |

**PUT 请求体（字段均可选，未传则保持原值）：**

**PUT Requester (optional, unsigned):**
```json
{
  "level": "debug",
  "perf_enabled": true,
  "perf_verbose": true,
  "slow_threshold_ms": 50
}
```

**运行时 API 覆盖：** 启动后可通过 `PUT /api/v1/process/admin/logging` 调整整个进程的日志与性能设置（重启后恢复为 YAML 中的值）。启用鉴权时，使用全局管理员凭据。

**Runs API over:** can adjust the log and performance settings of the entire process (reconstructed to YAML values) by `PUT /api/v1/process/admin/logging` after start-up. When you enable access, use a global administrator certificate.

**典型线上排查：**

**Typical line-on-line check:**
```bash
# 只看慢请求 / 慢操作
curl --fail --cacert ./data/tls/ca.crt -X PUT https://localhost:8080/api/v1/process/admin/logging \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"perf_enabled":true,"perf_verbose":false,"slow_threshold_ms":200}'

# 打开完整 Debug + 全量性能日志
curl --fail --cacert ./data/tls/ca.crt -X PUT https://localhost:8080/api/v1/process/admin/logging \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"level":"debug","perf_enabled":true,"perf_verbose":true}'

# 恢复安静模式
curl --fail --cacert ./data/tls/ca.crt -X PUT https://localhost:8080/api/v1/process/admin/logging \
  -H "Authorization: Bearer $ACCESS_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"level":"info","perf_enabled":true,"perf_verbose":false}'
```

---

<a id="5-数据完整性检查"></a>

### 5. 数据完整性检查 / 5. Data integrity checks

```
GET /api/v1/databases/{databaseID}/admin/check
```

执行只读巡检：检查 Study 元数据引用的 SSTable 是否存在且可打开，报告本地缺失、不可读、remote-only 和孤儿 `.edb` 文件。可加 `?quick=1` 只做元数据/文件存在性检查，不打开 SSTable。正常返回 `200`；发现 error 级问题时返回 `409`，响应体仍包含完整检查结果。

Execute a read-only inspection: Checks whether the StSTable referenced by Study metadata is available and can be opened, reporting local missing, unreadable, remote-only and orphan `.edb` files. Add `?quick=1` to check only for metadata/file existential and do not open SSTable. Return `200` normally; return `409` when you find an error. The response still contains complete results.

大库建议使用异步模式：

The library proposes to use a walk-through mode:

```
GET /api/v1/databases/{databaseID}/admin/check?async=1&quick=1
GET /api/v1/databases/{databaseID}/admin/check/jobs/{job_id}
```

---

<a id="6-研究管理"></a>

### 6. 研究管理 / 6. Research management

<a id="61-创建研究"></a>

#### 6.1 创建研究 / 6.1 Creation of research

```
POST /api/v1/databases/{databaseID}/studies
Content-Type: application/json
```

**请求体：**（不要包含 `study_id`，传了会返回 `400`）

**Requestor:** (do not include `study_id`, fax will return `400`)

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

**Response:** `201 Created`, returns full Study object

---

<a id="62-列出所有研究"></a>

#### 6.2 列出所有研究 / 6.2 List of all studies

```
GET /api/v1/databases/{databaseID}/studies
```

**响应：**

**Response:**
```json
{
  "study_ids": ["study-001", "study-002"],
  "count": 2
}
```

---

<a id="63-获取研究详情"></a>

#### 6.3 获取研究详情 / 6.3 Access to research details

```
GET /api/v1/databases/{databaseID}/studies/{id}
```

**响应：** `200 OK`，返回完整 Study 对象

**Response:** `200 OK`, returns full Study object

---

<a id="64-更新研究"></a>

#### 6.4 更新研究 / 6.4 Update of the study

```
PATCH /api/v1/databases/{databaseID}/studies/{id}
Content-Type: application/json
```

**请求体：** 可更新名称和属性。通道定义在创建时确定。

**Requester:** can update the name and attribute. The channel definition is determined when you are created.

```json
{
  "name": "Updated Name",
  "attributes": {
    "lab": "New Lab"
  }
}
```

**响应：** `200 OK`，返回更新后的 Study 对象

**Response:** `200 OK`, returns the updated Study object

---

<a id="65-删除研究"></a>

#### 6.5 删除研究 / 6.5 Delete the study

```
DELETE /api/v1/databases/{databaseID}/studies/{id}
```

**响应：**

**Response:**
```json
{"status": "deleted"}
```

---

<a id="66-搜索研究"></a>

#### 6.6 搜索研究 / 6.6 Search studies

```
GET /api/v1/databases/{databaseID}/studies/search?lab=NeuroLab&paradigm=Resting%20State
```

**查询参数：** 任意属性键值对（至少提供一个）

**query parameter:** Any attribute key pair (at least one provided)

**响应：**

**Response:**
```json
{
  "studies": [ ... ],
  "count": 1
}
```

---

<a id="7-edfbdf-导出"></a>

### 7. EDF/BDF 导出 / 7. EDF/BDF Export

Python 客户端通过 TCP 上传结构化数据。导出时，客户端读取 Study 元数据、样本和事件，在本地生成 EDF/BDF 文件。服务端不提供 EDF/BDF 文件导入或导出接口。

The Python client uploads structured data over TCP. For export, it reads study metadata, samples and events and writes EDF/BDF files locally. The server has no EDF/BDF file import or export endpoint.

---

<a id="8-通道数据操作"></a>

### 8. 通道数据操作 / 8. Channel data operations

<a id="81-查询通道数据"></a>

#### 8.1 查询通道数据 / 8.1 Query channel data

```
GET /api/v1/databases/{databaseID}/studies/{id}/channels/{ch}/data
```

**查询参数（三选一）：**

**query parameters (three or three):**

| 参数<br>Parameters | 类型<br>Type | 说明<br>Annotations |
|---|---|---|
| `start`, `end` | int64 | 时间范围（微秒）<br>Time range (microseconds) |
| `idx_start`, `idx_end` | uint64 | 采样点索引范围<br>Sample Point Index Range |
| `reference` / `ref` | string | 查询时重参考；如 `reference=1` 或 `reference=1,2`，返回目标通道物理值减去参考通道物理值均值<br>Re-reference when searching; e. g. `reference=1` or `reference=1,2`, return target channel physics value minus reference channel physics average |
| （无）<br>(none) | - | 返回该通道全部数据<br>Returns all data from the channel |

**响应：**

**Response:**
```json
{
  "study_id": "study-001",
  "channel_id": 0,
  "sample_count": 2560,
  "samples": [10, 20, 30, ...]
}
```

**重参考响应示例：**

**Rereference response example:**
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

Rereferences the currently supported int16 EEG channel; calculates that the original stored data is completed when searching.

---

<a id="82-写入单个采样点"></a>

#### 8.2 写入单个采样点 / 8.2 Writing of individual sampling points

```
POST /api/v1/databases/{databaseID}/studies/{id}/channels/{ch}/data
Content-Type: application/json
```

**请求体（JSON）：**

**Requestor (JSON):**
```json
{
  "sample_index": 0,
  "value": 42
}
```

- `sample_index`: 采样点索引，`0` 表示自动分配下一个可用索引<br>`sample_index`: Sample Point Index, `0` indicates the automatic allocation of the next available index
- `value`: int16 采样值<br>`value`: int16 sample value

**请求体（Protobuf）：**

**Request (Protobuf):**

使用 `proto/eegdb/v1/protocol.proto` 生成的 `WriteSampleRequest`。 URL 中的 study/channel 是 HTTP 路由的权威值。

The `WriteSampleRequest` generated using `proto/eegdb/v1/protocol.proto`. The URL study/channel is the authoritative value of the HTTP route.

Content-Type: `application/protobuf`

Protobuf 请求对应 `WriteSampleResponse`；JSON 请求对应：

Protobuf requests corresponding to `WriteSampleResponse`; JSON requests responding:
```json
{"status": "ok"}
```

---

<a id="83-批量写入采样点"></a>

#### 8.3 批量写入采样点 / 8.3 Batch Writing Sample Points

```
POST /api/v1/databases/{databaseID}/studies/{id}/batch?channel={ch_id}
Content-Type: application/json
```

**请求体（唯一模式）：**

**Requester (single mode):**
```json
{
  "start_index": 0,
  "values": [10, 20, 30, 40, 50]
}
```

**Protobuf 格式：**

**Protobuf format:**

Content-Type: `application/protobuf`

使用 `proto/eegdb/v1/protocol.proto` 生成的 `WriteBatchRequest`：

Use `proto/eegdb/v1/protocol.proto` Generated `WriteBatchRequest` ：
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

Protobuf requests corresponding to `WriteBatchResponse`; JSON requests responding:
```json
{
  "status": "ok",
  "written": 5
}
```

---

<a id="84-刷新-memtable"></a>

#### 8.4 刷新 MemTable / 8.4 Refresh MemTable

```
POST /api/v1/databases/{databaseID}/studies/{id}/flush
```

将内存中的数据刷新到 SSTable 持久化存储。

Refreshs memory data to SSTable Enduring Storage.

**响应：**

**Response:**
```json
{"status": "flushed"}
```

---

<a id="protobuf-二进制格式详解"></a>

## Protobuf 二进制格式详解 / Protobuf Binary Detail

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

<a id="writebatchrequest二进制编码"></a>

### WriteBatchRequest（二进制编码） / WriteBatchRequest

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

DataType:
- `0x01` → int16_data（每个 2 字节）<br>`0x01` <unk>int16_data (each 2 bytes)
- `0x02` → int24_data（每个 4 字节）<br>`0x02` <unk>int24_data (4 bytes each)
- `0x03` → float_data（每个 4 字节）<br>`0x03` <unk> float_data (4 bytes each)
- `0x04` → double_data（每个 8 字节）<br>`0x04` <unk>doule_data (8 bytes each)
- `0x05` → int64_data（每个 8 字节）<br>`0x05` <unk>int64_data (8 bytes each)

### WriteBatchResponse

```
+-----------+----------------+-----------+
| statusLen |  statusBytes   |  written  |
|  4 bytes  |    N bytes     |  4 bytes  |
| uint32 LE |     UTF-8      | int32 LE  |
+-----------+----------------+-----------+
```

---

<a id="错误响应"></a>

## 错误响应 / Error Response

所有错误返回 JSON 格式：

All errors returned to JSON format:

```json
{"error": "错误描述信息"}
```

常见 HTTP 状态码：

Common HTTP status code:

| 状态码<br>Status Code | 含义<br>Meaning |
|---|---|
| `400` | 请求参数错误<br>Request parameter error |
| `404` | 研究不存在<br>Research does not exist |
| `405` | HTTP 方法不允许<br>HTTP Method Not permitted |
| `409` | 资源冲突（如研究已存在）<br>Resource conflicts (e.g., where research already exists) |
| `500` | 服务器内部错误<br>Internal server error |

---

<a id="完整使用示例"></a>

## 完整使用示例 / Full use example

以下示例使用 [快速开始](../README.md#快速开始) 取得的 `ACCESS_TOKEN` 和本地证书。查询需要逐库读权限，创建、写入和 flush 需要逐库写权限。

The following examples are used for `ACCESS_TOKEN` and local certificates obtained by [快速开始](../README.md#快速开始). A search requires library-by-pool permissions, and creation, writing and flush requires library-by-case permissions.

```bash
DB_API=https://localhost:8080/api/v1/databases/default
eegdb_api() {
  curl --fail --silent --show-error --cacert ./data/tls/ca.crt \
    -H "Authorization: Bearer $ACCESS_TOKEN" "$@"
}
```

<a id="查询已上传的-edf"></a>

### 查询已上传的 EDF / Query Uploaded EDF

把 `STUDY_ID` 设为上传输出的 Study ID。索引查询使用半开区间 `[100, 200)`。

Sets `STUDY_ID` as the Study ID from above. Index query uses a semi-open space `[100, 200)`.

```bash
eegdb_api "$DB_API/studies/$STUDY_ID"
eegdb_api "$DB_API/studies/$STUDY_ID/channels/0/data?idx_start=100&idx_end=200"
```

使用 [Python 客户端 CLI](https://github.com/EEG-DB/eegdb_client_py#cli) 在本地导出记录。

Export the recording locally with the Python CLI.

```sh
eegdb-client download "$STUDY_ID" -o exported.edf
```

<a id="创建-study-并写入样本"></a>

### 创建 Study 并写入样本 / Create Study and write samples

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


## 脑磁采集元数据 / MEG acquisition metadata

创建 Study 时可提交 `acquisition_metadata` 对象，查询 Study 详情时返回同一结构。版本 1 包含模态列表、FIF 起始采样编号、可选测量时间、按 `channel_id` 关联的传感器元数据、设备到头坐标变换和数字化点。通道类型、单位和采样率继续使用 `channels`。磁强计使用 FLOAT64 和 T，梯度计使用 FLOAT64 和 T/m。使用 `studies/search?acquisition_modality=meg` 查询含 MEG 的 Study。

Study creation accepts an optional `acquisition_metadata` object and Study detail returns the same structure. Version 1 includes modalities, the FIF first sample, optional measurement time, sensors keyed by `channel_id`, the device-to-head transform, and digitization points. Channel type, unit, and sampling rate remain in `channels`. Magnetometers use FLOAT64 in T and gradiometers use FLOAT64 in T/m. Use `studies/search?acquisition_modality=meg` to find Studies containing MEG.

## 信号区间和事件分析

- 单通道及多通道 JSON 中的 `spans` 使用原始索引 `[start, end)`，与紧凑的 `samples` 顺序一致。重参考先按真实采样位置求交集，再对各通道标定后的物理值求差。PSD 拒绝跨缺口的窗口。
- Epoch 的 `sample_rate` 是公共采样率，`pre_samples` 是事件在窗口内的样本位置。事件和前后窗分别对齐到最近的样本。时轴由 `(i - pre_samples) * 1000 / sample_rate` 计算。
- Epoch 和 ERP 仅接受全部所选通道窗口完整、数值有限的事件。候选数 `candidate_count` 等于有效数 `count`、越界或不足长度的 `boundary_count`、缺口数 `gap_count`、无效数 `invalid_count` 及伪迹拒绝数 `rejected_count` 之和。没有有效窗口时，ERP 均值和时间轴均为空数组。
