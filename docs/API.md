# HTTP 接口 / HTTP API

在 [配置](../config.example.yaml) 中启用 `server.http_enabled: true`，重启后访问 HTTPS 8080。`GET /health` 返回 `{"status":"ok"}`，`/swagger/` 提供交互文档。示例使用 Bash、curl、Python 3 和自动签发的 CA，在测试库中创建一条记录。先按 [TLS 部署](TLS.md) 配置证书。

## 账户和权限

首次运行可交互创建管理员。无人值守时在服务启动前通过标准输入向 `./bin/eegdb --config eegdb.yaml user create admin --password-stdin` 提供密码。停服后可用 `user reset-password USERNAME` 重设密码。`database create NAME` 和 `database list` 管理库目录。

用户名由 3–64 个 ASCII 字母、数字、点、下划线或短横线组成。密码为 12–1024 个 UTF-8 字节，不能全为空白或重复的同一字符。

登录提交 `username` 和 `password`。后续请求发送 `Authorization: Bearer <access_token>`。`auth.session_idle_timeout: 0s` 关闭空闲过期。退出调用 `POST /api/v1/auth/logout`。修改本人密码使用 `current_password` 和 `new_password`。全局管理员以 `username`、`password` 和 `is_admin` 创建账户，通过 `{"permission":"read"}` 或 `{"permission":"write"}` 按库授权。删除用户接口停用账户。人员登记、账户和管理操作要求全局管理员。平台标注还验证所有者和任务角色。

## 查询限制 / Query limits

以下为示例配置。批量窗口按请求宽度乘通道数累计，缺口和重叠都计入。大查询可按时间拆批，复现时固定快照 ID。

The example configuration charges batch windows by requested width times channel count, including gaps and overlaps. Split large reads by time and pin a snapshot for reproducibility.

| 配置 / Setting | 示例值 / Value | 范围 / Scope |
| --- | ---: | --- |
| `query.max_samples` | 1,000,000 | 样本预算 / Sample budget |
| `query.max_read_samples` | 0 | 读取预算，0 不限 / Read budget, zero for unlimited |
| `query.max_concurrent` | 16 | 并发查询 / Concurrent queries |
| `query.timeout` | 30s | HTTP 请求 / HTTP requests |

常见错误包括参数无效 400、认证失败 401、权限不足 403、资源不可见 404、版本冲突 409、请求超限 413 和查询繁忙 429。用响应头 `X-Request-ID` 关联访问日志。遇到版本冲突应先核对最新内容。

## 从写入到查询 / Write and read

```bash
set -euo pipefail
base=https://localhost:8080/api/v1
http() { curl --fail --silent --show-error --cacert ./data/tls/ca.crt "$@"; }
read -rp 'Username: ' username
read -rsp 'Password: ' password
echo
token=$(printf '%s' "$password" | python3 -c 'import json,sys; print(json.dumps(dict(username=sys.argv[1],password=sys.stdin.read())))' "$username" |
  http --json @- "$base/auth/login" | python3 -c 'import json,sys; print(json.load(sys.stdin)["access_token"])' )
unset password
api() { http -H "Authorization: Bearer $token" "$@"; }
studies="$base/databases/default/studies"
sid=$(api --json '{"name":"demo","channels":[{"channel_id":0,"label":"F3","type":"EEG","unit":"uV","sample_rate":256,"data_type":1,"digital_min":-32768,"digital_max":32767,"physical_min":-500,"physical_max":500}]}' "$studies" | python3 -c 'import json,sys; print(json.load(sys.stdin)["study_id"])' )
api --json '{"start_index":0,"values":[12,0,-8,9]}' "$studies/$sid/batch?channel=0"
api "$studies/$sid/channels/0/data?idx_start=0&idx_end=4&physical=true"
api -X POST "$base/auth/logout"
unset token
```

## 数据契约

- Study 包含通道定义、属性及可选 `acquisition_metadata` 和 `source_file`。按创建响应的 `study_id` 访问。单点写入 `{"sample_index":4,"value":10}`，JSON 单点和批次均为 INT16。批量写入需指定 `channel`。样本请求体上限 64 MiB。发送 `application/protobuf` 或 `application/x-protobuf` 时直接序列化 `WriteSampleRequest` 或 `WriteBatchRequest`，批次按通道类型传输小端样本。Studio 通过 TCP `UpdateStudyRequest.ingest_state` 设置 `importing`、`ready` 或 `failed`。HTTP Study 更新接口当前不接受该字段。
- 单通道读使用半开索引范围或相对微秒 `start`、`end`。多通道使用逗号分隔的 `ids` 和索引边界。`physical=true` 请求标定值。Arrow 接口输出单通道数据。跨记录或要固定快照时用[批量窗口](windows.md)。
- 事件写入使用 `{"events":[...]}`。POST 追加，PUT 替换。事件时间按采集时钟解释，转换为相对时间需扣除录制原点。独立[标注集](ANNOTATIONS.md)和[质量标记](QUALITY.md)各有接口。
- [人员登记](PEOPLE.md)、[查重](DUPLICATES.md)和[冻结数据集](DATASETS.md)分别处理身份、重复信号和版本发布。冻结必须随每个成员提交 `split`。
- `POST /admin/jobs` 使用 `{"type":"check","quick":true}`，返回 202。用任务 ID 查询或请求取消。`/admin/compact` 触发合并。`/metrics` 和 `/api/v1/process/admin/debug/pprof/` 受[诊断配置](OBSERVABILITY.zh-CN.md)控制。

## 进程接口 / Process endpoints

| 方法 / Method | 路径 / Path | 权限 / Access | 查询参数 / Query |
| --- | --- | --- | --- |
| PUT | `/api/v1/account/password` | account | — |
| POST | `/api/v1/admin/auth/rotate-signing-key` | admin | — |
| DELETE | `/api/v1/admin/sessions/{sessionID}` | admin | — |
| GET | `/api/v1/admin/users` | admin | — |
| POST | `/api/v1/admin/users` | admin | — |
| DELETE | `/api/v1/admin/users/{userID}` | admin | — |
| POST | `/api/v1/admin/users/{userID}/enable` | admin | — |
| PUT | `/api/v1/admin/users/{userID}/password` | admin | — |
| PUT | `/api/v1/admin/users/{userID}/permissions/{databaseID}` | admin | — |
| DELETE | `/api/v1/admin/users/{userID}/permissions/{databaseID}` | admin | — |
| PUT | `/api/v1/admin/users/{userID}/role` | admin | — |
| GET | `/api/v1/admin/users/{userID}/sessions` | admin | — |
| POST | `/api/v1/auth/login` | public | — |
| POST | `/api/v1/auth/logout` | account | — |
| GET | `/api/v1/process/admin/logging` | admin | — |
| PUT | `/api/v1/process/admin/logging` | admin | — |
| PATCH | `/api/v1/process/admin/logging` | admin | — |
| GET | `/health` | public | — |
| GET | `/metrics` | admin | — |

## 数据库接口 / Database endpoints

以下路径相对库根路径。每次请求替换路径中的 ID。

Append these paths to `/api/v1/databases/{databaseID}` and substitute the actual IDs.

| 方法 / Method | 路径 / Path | 权限 / Access | 查询参数 / Query |
| --- | --- | --- | --- |
| GET | `/admin/check` | admin | quick, async |
| GET | `/admin/check/jobs/{jobID}` | admin | — |
| POST | `/admin/compact` | admin | study_id |
| GET | `/admin/jobs` | admin | — |
| POST | `/admin/jobs` | admin | — |
| GET | `/admin/jobs/{jobID}` | admin | — |
| DELETE | `/admin/jobs/{jobID}` | admin | — |
| GET | `/datasets` | read | — |
| POST | `/datasets` | write | — |
| GET | `/datasets/{snapshotID}` | read | — |
| GET | `/datasets/{snapshotID}/check` | read | — |
| POST | `/duplicates/check` | read | — |
| POST | `/persons/distinct` | admin | — |
| POST | `/persons/merge` | admin | — |
| POST | `/persons/merges/{mergeID}/undo` | admin | — |
| GET | `/persons/{personID}/history` | admin | — |
| GET | `/persons/{personID}/studies` | admin | — |
| GET | `/stats` | read | — |
| GET | `/studies` | read | — |
| POST | `/studies` | write | — |
| GET | `/studies/search` | read | lab, paradigm, device_type, population, condition, session |
| GET | `/studies/{studyID}` | read | — |
| DELETE | `/studies/{studyID}` | write | — |
| PATCH | `/studies/{studyID}` | write | — |
| GET | `/studies/{studyID}/annotation-sets` | read | set_id |
| POST | `/studies/{studyID}/annotation-sets` | write | — |
| GET | `/studies/{studyID}/annotation-sets/{setID}` | read | revision |
| POST | `/studies/{studyID}/annotation-sets/{setID}/publish` | write | — |
| POST | `/studies/{studyID}/annotation-sets/{setID}/revisions` | write | — |
| GET | `/studies/{studyID}/annotation-tasks` | read | — |
| POST | `/studies/{studyID}/annotation-tasks` | write | — |
| GET | `/studies/{studyID}/annotation-tasks/{taskID}` | read | — |
| POST | `/studies/{studyID}/annotation-tasks/{taskID}/publish` | write | — |
| POST | `/studies/{studyID}/annotation-tasks/{taskID}/review` | write | — |
| POST | `/studies/{studyID}/annotation-tasks/{taskID}/submit` | write | — |
| POST | `/studies/{studyID}/batch` | write | channel |
| GET | `/studies/{studyID}/channels/data` | read | ids, idx_start, idx_end, physical |
| GET | `/studies/{studyID}/channels/{channelID}/arrow` | read | idx_start, idx_end |
| GET | `/studies/{studyID}/channels/{channelID}/data` | read | idx_start, idx_end, start, end, physical |
| POST | `/studies/{studyID}/channels/{channelID}/data` | write | — |
| GET | `/studies/{studyID}/events` | read | start, end, channel, code, type, trial_id, source |
| PUT | `/studies/{studyID}/events` | write | — |
| POST | `/studies/{studyID}/events` | write | — |
| POST | `/studies/{studyID}/flush` | write | — |
| GET | `/studies/{studyID}/person` | read | — |
| POST | `/studies/{studyID}/person` | admin | — |
| POST | `/studies/{studyID}/person/unlink` | admin | — |
| GET | `/studies/{studyID}/quality` | read | type, severity, source, channel, idx_start, idx_end, start, end |
| POST | `/studies/{studyID}/quality` | write | — |
| DELETE | `/studies/{studyID}/quality/{annotationID}` | write | — |
| PATCH | `/studies/{studyID}/quality/{annotationID}` | write | — |
| POST | `/windows` | read | — |

## English

Enable `server.http_enabled`, restart and verify `GET /health` on HTTPS port 8080. The Bash example uses curl with JSON support, Python 3 and the generated CA to create a test study, write four samples and read calibrated values. See `/swagger/` for the interactive API and [OpenAPI](swagger.json) for schemas.

Bootstrap the administrator interactively or supply a password on stdin to `user create admin --password-stdin` before startup. Reset passwords offline with `user reset-password USERNAME`. Usernames allow 3–64 ASCII letters, digits, dots, underscores or hyphens. Passwords require 12–1024 UTF-8 bytes and must avoid whitespace-only or repeated-character values. Log in with username and password and send the returned access token as a Bearer credential. Zero disables idle expiry. Logout ends the session. Change your password with `current_password` and `new_password`. Administrators create users with `username`, `password` and `is_admin` and assign `read` or `write` via the database permission endpoint. DELETE on a user disables the account. Identity management and administrative routes require a global administrator. Ownership and task checks also apply to research labels.

A study contains channels, attributes and optional acquisition and source metadata. JSON writes accept INT16 values with `sample_index` and `value` or `start_index` and `values`. Specify the batch channel in the query. The 64 MiB sample endpoints also accept raw Protobuf write messages with little-endian typed batches. Single-channel reads accept half-open indices or relative microseconds. Multi-channel reads take comma-separated IDs and indices. Use Arrow for one channel or windows for multiple studies and frozen reads.

POST appends events and PUT replaces them using an `events` array. Convert acquisition times to relative times using the recording origin. Quality marks and versioned labels are separate resources. Freeze datasets with explicit splits. Background jobs accept `check` with optional `quick`, returning 202. Poll or cancel by job ID. Use the compact route for compaction.

Handle 400 for invalid input, 401 for missing or invalid credentials, 403 for denied access, 404 for unavailable resources and 409 for conflicts. Reduce large batches on 413 and back off on 429. Use `X-Request-ID` to correlate errors with access logs.
