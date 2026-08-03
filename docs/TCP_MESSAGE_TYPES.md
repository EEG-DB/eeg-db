# TCP Protobuf Envelope Field Registry

EEGDB 当前只支持 Protobuf TCP v1。协议不再使用独立的 `uint8 msg_type`；消息类型由 `Envelope.body` 的 Protobuf `oneof` 字段决定。本表记录 `proto/eegdb/v1/protocol.proto` 中冻结的字段号，而不是帧内额外字节。

已有字段号不能改名复用或重新分配。新增消息时必须同时更新 schema、Go/Python 生成代码、golden frames 和协议测试。

## 会话与控制

| Field | Envelope body | Direction |
|---:|---|---|
| `10` | `handshake_request` | client → server |
| `11` | `handshake_response` | server → client |
| `12` | `auth_request` | client → server |
| `13` | `auth_response` | server → client |
| `14` | `heartbeat_request` | client → server |
| `15` | `heartbeat_response` | server → client |
| `16` | `close_request` | client → server |

## Study catalog

| Field | Envelope body | Direction |
|---:|---|---|
| `20` / `21` | `create_study_request` / `create_study_response` | client → server / server → client |
| `22` / `23` | `list_studies_request` / `list_studies_response` | client → server / server → client |
| `24` / `25` | `get_study_request` / `get_study_response` | client → server / server → client |
| `26` / `27` | `search_studies_request` / `search_studies_response` | client → server / server → client |
| `28` / `29` | `update_study_request` / `update_study_response` | client → server / server → client |
| `30` / `31` | `delete_study_request` / `delete_study_response` | client → server / server → client |

## Signal read/write

| Field | Envelope body | Direction |
|---:|---|---|
| `40` / `41` | `write_sample_request` / `write_sample_response` | client → server / server → client |
| `42` / `43` | `write_batch_request` / `write_batch_response` | client → server / server → client |
| `44` / `45` | `read_batch_request` / `read_batch_response` | client → server / server → client |
| `46` / `47` | `read_compressed_batch_request` / `read_compressed_batch_response` | client → server / server → client |
| `48` / `49` | `query_channel_request` / `query_channel_response` | client → server / server → client |
| `50` / `51` | `flush_study_request` / `flush_study_response` | client → server / server → client |

## Events、统计与错误

| Field | Envelope body | Direction |
|---:|---|---|
| `60` / `61` | `write_events_request` / `write_events_response` | client → server / server → client |
| `62` / `63` | `read_events_request` / `read_events_response` | client → server / server → client |
| `70` / `71` | `stats_request` / `stats_response` | client → server / server → client |
| `100` | `error_response` | server → client |

## 分配规则

- `Envelope.protocol_version` 当前必须为 `1`。
- 请求和响应通过 `request_id` 配对，并回显握手选择的 `database_id`。
- 新请求/响应优先使用相邻字段号，但不能占用或复用历史字段号。
- 删除消息时保留对应字段号为 `reserved`，不得赋予不同语义。
- `DataType`、`BlockCodec` 和 `ErrorCode` 的枚举值同样属于线协议契约。
- 权威定义始终是 [`protocol.proto`](../proto/eegdb/v1/protocol.proto)；本表是阅读索引。
