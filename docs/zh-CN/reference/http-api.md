# HTTP 接口

[文档目录](../../../README.md#文档目录) · [参考手册](README.md) · [English](../../en/reference/http-api.md)

在 [配置](../../../config.example.yaml) 中启用 `server.http_enabled: true`，重启后访问 HTTPS 8080。`GET /health` 返回 `{"status":"ok"}`，`/swagger/` 提供交互文档。示例使用 Bash、curl、Python 3 和自动签发的 CA，在测试库中创建一条记录。先按 [TLS 部署](../security/tls.md) 配置证书。

## 先准备一个测试账户

使用有 `default` 库写权限的账户。下面的示例创建一条 Study 并留下四个样本，建议使用独立测试库。认证与授权见[账户指南](../security/access.md)。登录后的请求使用 `Authorization: Bearer <access_token>`，完成操作后注销。

## 查询限制

以下为示例配置。批量窗口按请求宽度乘通道数累计，缺口和重叠都计入。大查询可按时间拆批，复现时固定快照 ID。

| 配置 | 示例值 | 范围 |
| --- | ---: | --- |
| `query.max_samples` | 1,000,000 | 样本预算 |
| `query.max_read_samples` | 0 | 读取预算，0 不限 |
| `query.max_concurrent` | 16 | 并发查询 |
| `query.timeout` | 30s | HTTP 请求 |

常见错误包括参数无效 400、认证失败 401、权限不足 403、资源不可见 404、版本冲突 409、请求超限 413 和查询繁忙 429。用响应头 `X-Request-ID` 关联访问日志。遇到版本冲突应先核对最新内容。

## 验证 HTTPS

```bash
curl --cacert ./data/tls/ca.crt https://localhost:8080/health
```

预期返回 `{"status":"ok"}`。该响应仅表示进程可达。

## 从写入到查询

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
api "$studies/$sid/channels/0/data?idx_start=0&idx_end=4"
api -X POST "$base/auth/logout"
unset token
```

成功时写入响应确认 4 个点。最后一次读取返回原始值 `[12, 0, -8, 9]`。继续阅读[上传和重试](../write-data/README.md)。

## 数据契约

- Study 包含通道定义、属性及可选 `geometry`、`modalities`、`first_sample`、`measurement_time`、通道 `location` 和 `source_file`。按创建响应的 `study_id` 访问。单点写入 `{"sample_index":4,"value":10}`，JSON 单点和批次均为 INT16。批量写入需指定 `channel`。样本请求体上限 64 MiB。发送 `application/protobuf` 或 `application/x-protobuf` 时直接序列化 `WriteSampleRequest` 或 `WriteBatchRequest`，批次按通道类型传输小端样本。Studio 通过 TCP `UpdateStudyRequest.ingest_state` 设置 `importing`、`ready` 或 `failed`。HTTP Study 更新接口当前不接受该字段。
- 单通道读使用半开索引范围或相对微秒 `start`、`end`。多通道使用逗号分隔的 `ids` 和索引边界。`physical=true` 请求标定值。Arrow 接口输出单通道数据。跨记录或要固定快照时用[批量窗口](../query-data/README.md)。
- 事件写入使用 `{"events":[...]}`。POST 追加，PUT 替换。事件时间按采集时钟解释，转换为相对时间需扣除录制原点。独立[标注集](../research/annotations.md)和[质量标记](../research/quality.md)各有接口。
- [人员登记](../research/people.md)、[查重](../research/duplicates.md)和[冻结数据集](../research/datasets.md)分别处理身份、重复信号和版本发布。冻结必须随每个成员提交 `split`。
- `POST /admin/jobs` 使用 `{"type":"check","quick":true}`，返回 202。用任务 ID 查询或请求取消。`/admin/compact` 触发合并。`/metrics` 和 `/api/v1/process/admin/debug/pprof/` 受[诊断配置](../operations/observability.md)控制。

## 进程接口

| 方法 | 路径 | 权限 | 查询参数 |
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

## 数据库接口

以下路径相对库根路径。每次请求替换路径中的 ID。

| 方法 | 路径 | 权限 | 查询参数 |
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

[权限与会话](../security/access.md)
