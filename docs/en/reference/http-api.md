# HTTP API

[Documentation](../../../README.en.md#documentation) · [Reference](README.md) · [简体中文](../../zh-CN/reference/http-api.md)

Use a writer on the test database `default`. The example leaves four samples behind. Verify the raw values `[12, 0, -8, 9]`.

## Prerequisites

Enable `server.http_enabled`, restart and verify `GET /health` on HTTPS port 8080. The Bash example uses curl with JSON support, Python 3 and the generated CA to create a test study, write four samples and read raw values. See `/swagger/` for the interactive API and [OpenAPI](../../swagger.json) for schemas.

Bootstrap the administrator interactively or supply a password on stdin to `user create admin --password-stdin` before startup. Reset passwords offline with `user reset-password USERNAME`. Usernames allow 3–64 ASCII letters, digits, dots, underscores or hyphens. Passwords require 12–1024 UTF-8 bytes and must avoid whitespace-only or repeated-character values. Log in with username and password and send the returned access token as a Bearer credential. Zero disables idle expiry. Logout ends the session. Change your password with `current_password` and `new_password`. Administrators create users with `username`, `password` and `is_admin` and assign `read` or `write` via the database permission endpoint. DELETE on a user disables the account. Identity management and administrative routes require a global administrator. Ownership and task checks also apply to research labels.

## Query limits

The example configuration charges batch windows by requested width times channel count, including gaps and overlaps. Split large reads by time and pin a snapshot for reproducibility.

| Setting | Value | Scope |
| --- | ---: | --- |
| `query.max_samples` | 1,000,000 | Sample budget |
| `query.max_read_samples` | 0 | Read budget, zero for unlimited |
| `query.max_concurrent` | 16 | Concurrent queries |
| `query.timeout` | 30s | HTTP requests |

## Verify HTTPS

```bash
curl --cacert ./data/tls/ca.crt https://localhost:8080/health
```

Expect `{"status":"ok"}`. This confirms process reachability only.

## Write and read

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

## Data contracts

A study contains channels, attributes and optional `geometry`, `modalities`, `first_sample`, `measurement_time` and `source_file`. Channel definitions carry `location`, `coil_type` and `bad`. JSON writes accept INT16 values with `sample_index` and `value` or `start_index` and `values`. Specify the batch channel in the query. The 64 MiB sample endpoints also accept raw Protobuf write messages with little-endian typed batches. Single-channel reads accept half-open indices or relative microseconds. Multi-channel reads take comma-separated IDs and indices. Use Arrow for one channel or windows for multiple studies and frozen reads.

POST appends events and PUT replaces them using an `events` array. Convert acquisition times to relative times using the recording origin. Quality marks and versioned labels are separate resources. Freeze datasets with explicit splits. Background jobs accept `check` with optional `quick`, returning 202. Poll or cancel by job ID. Use the compact route for compaction.

## Process endpoints

| Method | Path | Access | Query |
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

## Database endpoints

Append these paths to `/api/v1/databases/{databaseID}` and substitute the actual IDs.

| Method | Path | Access | Query |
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

## Error handling

Handle 400 for invalid input, 401 for missing or invalid credentials, 403 for denied access, 404 for unavailable resources and 409 for conflicts. Reduce large batches on 413 and back off on 429. Use `X-Request-ID` to correlate errors with access logs.

[Access](../security/access.md)
