# TCP Protobuf v1

[协议定义 / Schema](../proto/eegdb/v1/protocol.proto) · [帧样本 / Golden frames](../tests/testdata/tcp_protobuf_v1/frames.json)

## 帧与会话

```text
"EDB" (3 bytes) | uint32 LE length | Envelope (length bytes) | uint32 LE CRC32C
CRC32C = Castagnoli(magic || encoded_length || serialized_envelope)
```

先验证长度在 1 字节到 64 MiB 之间，再分配缓冲区。校验覆盖收到的原始字节。`Envelope` 使用 `protocol_version=1`、`request_id`、`database_id` 和一个 `body`。响应通过请求 ID 对应。

1. 在 TLS 连接上发送 `HandshakeRequest`，握手读取超时 5 秒。选定库后每次请求重复同一 `database_id`。
2. 若 `auth_required` 为真，发送 `AuthRequest`，二选一提供用户名和密码或 `access_token`。服务端按请求复核会话、账户和权限。`HeartbeatRequest` 可维持活动。正数 `auth.session_idle_timeout` 按连接计时，默认 0 关闭。
3. 枚举可访问的库请单独连接，设置 `catalog_only=true` 并省略库 ID。启用认证时从 `AuthResponse.databases` 读取，否则从 `HandshakeResponse.databases` 读取，随后连接关闭。
4. 已认证会话遇到可恢复的坏帧会重新查找帧头，连续错误按上限退避。网络读超时与会话空闲超时独立。发送 `CloseRequest` 或关闭连接释放租约。

## 上传与下载

分批导入请用 `UpdateStudyRequest.ingest_state` 标明 `importing`、`ready` 或 `failed`。错误详情使用 `ingest_error`。读取 `Study.ingest_state` 核对进度，`AnnotationVersion.signal_revision` 标记保存标签时对应的信号版本。参见[上传和中断处理](api/signals.md)。

`CreateStudyRequest` 和 `Study` 包含 `subject_id`、`patient_id` 和 `attributes`。握手响应中的 `study_identifiers` 表示支持读写这两个编号。编号是库内可读的描述字段，不会自动登记人员。`UpdateStudyRequest` 中省略编号会保留原值，显式传空字符串会清空。传入 `attributes` 时整体替换研究属性。创建后不可修改通道定义。

创建 Study 后使用响应中的 `study.study_id`。`WriteBatchRequest` 按通道指定类型、起点、点数和 `samples_le`。每批核对 `written`。事件以 `WriteEvents` 分批提交，连接中断后先核对，避免重复追加。`FlushStudy` 可显式刷盘。

| 类型 / Type | 小端容器 / LE container | 字节 / Bytes |
| --- | --- | ---: |
| INT16 | int16 | 2 |
| INT24 | int32, −8388608…8388607 | 4 |
| FLOAT32 | float32 | 4 |
| FLOAT64 | float64 | 8 |
| INT64 | int64 | 8 |

1. 使用 `GetStudyRequest.include_coverage=true` 获取各通道范围和传输令牌。按通道独立读取。
2. `ReadBatch` 或 `ReadCompressedBatch` 设置 `indexed=true` 和 `end_index_exclusive`。按返回的 `spans` 分配紧凑样本。即使结果为空也按 `next_index` 推进，直至 `done`。
3. 压缩传输要求请求和响应的 `payload_version=1`。服务端按请求重新编码读取窗口。用实际 `compression_algorithm`、类型和点数解码。解码器 ABI 与载荷版本独立。
4. `ReadEvents` 使用 `page_size` 1–4096，从 `offset=0` 开始。续页回传响应中的 `transfer_token`，将 `offset` 设为 `next_offset`。当 `next_offset=0` 时事件读取完成。读完后以 `include_transfer_token=true` 复查令牌。若不同，丢弃不一致的下载并重读。

## 单通道查询 / Channel query

`QueryChannelRequest` 指定 `study_id`、`channel_id` 和索引范围 `start_index`、`end_index`，或时间范围 `start_time_us`、`end_time_us`。`physical=true` 请求按标定换算。`QueryChannelResponse` 同时返回类型、单位、实际点数、覆盖区间和小端样本。需要重参考或降采样时请求原始输入通道，在 Studio 中计算。

Choose one pair of bounds in `QueryChannelRequest`, either sample indices or relative microseconds. Set `physical` to request calibration. The response includes type, unit, count, spans and little-endian values. Read the source channels for referencing or downsampling in Studio.

<a id="research"></a>

## 科研数据 / Research operations

| 字段 / Fields | 请求 / Request | 操作 / Operations | 权限 / Permission |
|---|---|---|---|
| 80 / 81 | PersonRequest | LOOKUP | read |
| 80 / 81 | PersonRequest | LINK, UNLINK, MERGE, DISTINCT, UNDO, HISTORY, STUDIES | admin |
| 82 / 83 | AnnotationRequest | HISTORY, GET, LIST_TASKS, GET_TASK | read |
| 82 / 83 | AnnotationRequest | CREATE, REVISE, PUBLISH, CREATE_TASK, SUBMIT, REVIEW, PUBLISH_CONSENSUS | write |
| 84 / 85 | DatasetRequest | LIST, GET, CHECK | read |
| 84 / 85 | DatasetRequest | FREEZE | write |
| 86 / 87 | DuplicatesRequest | mode = file, signal, both | read |
| 88 / 89 | WindowsRequest | windows, snapshot_id | read |

[身份 / People](api/people.md) · [标注 / Labels](api/annotations.md) · [划分 / Splits](api/datasets.md) · [查重 / Duplicates](api/duplicates.md) · [窗口 / Windows](api/windows.md)

## Envelope.body

| 编号 / Tag | 字段 / Field | 消息 / Message |
| ---: | --- | --- |
| 10 | `handshake_request` | `HandshakeRequest` |
| 11 | `handshake_response` | `HandshakeResponse` |
| 12 | `auth_request` | `AuthRequest` |
| 13 | `auth_response` | `AuthResponse` |
| 14 | `heartbeat_request` | `HeartbeatRequest` |
| 15 | `heartbeat_response` | `HeartbeatResponse` |
| 16 | `close_request` | `CloseRequest` |
| 20 | `create_study_request` | `CreateStudyRequest` |
| 21 | `create_study_response` | `CreateStudyResponse` |
| 22 | `list_studies_request` | `ListStudiesRequest` |
| 23 | `list_studies_response` | `ListStudiesResponse` |
| 24 | `get_study_request` | `GetStudyRequest` |
| 25 | `get_study_response` | `GetStudyResponse` |
| 26 | `search_studies_request` | `SearchStudiesRequest` |
| 27 | `search_studies_response` | `SearchStudiesResponse` |
| 28 | `update_study_request` | `UpdateStudyRequest` |
| 29 | `update_study_response` | `UpdateStudyResponse` |
| 30 | `delete_study_request` | `DeleteStudyRequest` |
| 31 | `delete_study_response` | `DeleteStudyResponse` |
| 40 | `write_sample_request` | `WriteSampleRequest` |
| 41 | `write_sample_response` | `WriteSampleResponse` |
| 42 | `write_batch_request` | `WriteBatchRequest` |
| 43 | `write_batch_response` | `WriteBatchResponse` |
| 44 | `read_batch_request` | `ReadBatchRequest` |
| 45 | `read_batch_response` | `ReadBatchResponse` |
| 46 | `read_compressed_batch_request` | `ReadCompressedBatchRequest` |
| 47 | `read_compressed_batch_response` | `ReadCompressedBatchResponse` |
| 48 | `query_channel_request` | `QueryChannelRequest` |
| 49 | `query_channel_response` | `QueryChannelResponse` |
| 50 | `flush_study_request` | `FlushStudyRequest` |
| 51 | `flush_study_response` | `FlushStudyResponse` |
| 60 | `write_events_request` | `WriteEventsRequest` |
| 61 | `write_events_response` | `WriteEventsResponse` |
| 62 | `read_events_request` | `ReadEventsRequest` |
| 63 | `read_events_response` | `ReadEventsResponse` |
| 70 | `stats_request` | `StatsRequest` |
| 71 | `stats_response` | `StatsResponse` |
| 80 | `person_request` | `PersonRequest` |
| 81 | `person_response` | `PersonResponse` |
| 82 | `annotation_request` | `AnnotationRequest` |
| 83 | `annotation_response` | `AnnotationResponse` |
| 84 | `dataset_request` | `DatasetRequest` |
| 85 | `dataset_response` | `DatasetResponse` |
| 86 | `duplicates_request` | `DuplicatesRequest` |
| 87 | `duplicates_response` | `DuplicatesResponse` |
| 88 | `windows_request` | `WindowsRequest` |
| 89 | `windows_response` | `WindowsResponse` |
| 100 | `error_response` | `ErrorResponse` |

## English

Validate the envelope length (1 byte to 64 MiB) before allocation. Compute CRC32C over the exact incoming header and payload. Set protocol version 1, correlate requests by ID and select one body from the table.

Handshake over TLS within five seconds. Repeat the database ID on every request. If authentication is required, supply either credentials or a token. The server rechecks authorization on each request. For a one-shot catalog connection, set `catalog_only` without a database ID. Read the authorized names from the auth response or, when authentication is disabled, the handshake. Normal connections release their lease on close. Authorized heartbeats refresh a positive per-connection idle timeout. Zero disables it. I/O timeouts are independent. Recoverable frame errors after authentication trigger a bounded search for magic and backoff.

Use the returned study ID and send contiguous typed little-endian batches. Check every sample and event acknowledgement before retrying. Request coverage first. Read each channel with indexed half-open bounds and unpack by span. Advance with `next_index` even across empty pages until `done`. Compressed requests and responses require payload version 1. Decode the returned algorithm, type and count independently of decoder ABI. Page through events from offset zero with 1–4096 events per page. Echo the event transfer token and advance by `next_offset` until it is zero. Request the transfer token again and repeat the download if it changed.

Study creation and retrieval include `subject_id` and `patient_id`. Omit either identifier on update to preserve it or send an empty string to clear it. Attributes replace the entire attribute set. These fields are visible to database readers and do not establish person assignments.

TCP supports layer definitions for annotation sets and requires explicit dataset splits. `Study.ingest_state` is updated through `UpdateStudyRequest` and accepts `importing`, `ready` or `failed` with an optional error detail. `AnnotationVersion.signal_revision` reports the signal revision used when saving labels. `Study` exposes import state through TCP, while signal revision is available in the Storage metadata API. Refer to the linked research guides for visibility and validation rules. See [testing](TESTING.md) for schema generation and Studio interoperability.

[上传流程 / Upload](api/signals.md) · [文档目录 / Guides](README.md)
