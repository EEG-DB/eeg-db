# EEGDB TCP Protobuf v1

客户端与服务端使用 Protobuf v1 Envelope，通过 TLS TCP 交换请求和响应。

Clients and servers exchange Protobuf v1 Envelopes over TLS TCP.

## Frame

<a id="中文说明"></a>

### 中文说明 / Chinese notes

每个 TCP 帧由 3 字节 `EDB` magic、4 字节小端 Envelope 长度、Protobuf Envelope 和 4 字节 CRC32C 组成。长度只包含 Envelope，最大为 64 MiB；CRC 覆盖 magic、原始长度字节和原始 Envelope 字节。

Each TCP frame consists of 3 byte `EDB` magic, 4 byte small end Envelope length, Protobuf Envelope and 4 byte CRC32C. Length contains only Envelope with a maximum of 64 MiB; CRC covers magic, original long bytes and original Envelope bytes.

```text
+----------+------------------+----------------+------------------+
| Magic    | Envelope length  | Envelope       | CRC32C           |
| "EDB" 3B | uint32 LE 4B     | N bytes        | uint32 LE 4B     |
+----------+------------------+----------------+------------------+
```

`Envelope length`只计算了被序列化的Protobuf `Envelope`. 它必须在1字节到64个米B之间. CRC32C使用 Castagnoli 多诺米克并覆盖收到的精确字节:

`Envelope length` counts only the serialized Protobuf `Envelope`. It must be between 1 byte and 64 MiB. CRC32C uses the Castagnoli polynomial and covers the exact received bytes:

```text
CRC32C(Magic || encoded_length || serialized_envelope)
```

接收器在分配信封缓冲器之前必须验证长度,并且必须在收到的字节上计算CRC,而不是重排消息.

The receiver must validate the length before allocating the envelope buffer and must calculate CRC over the received bytes rather than a reserialized message.

## Database selection

<a id="中文说明-1"></a>

### 中文说明 / Chinese notes

普通数据库连接在握手时指定 `database_id`。授权后服务端获取该库的租约。后续每个请求都必须重复相同 ID，尝试切换数据库会返回 `ERROR_CODE_INVALID_REQUEST`。响应回显所选 ID。

For a database session, set `database_id` in the handshake and repeat it in every request. Responses echo that ID. Changing it returns `ERROR_CODE_INVALID_REQUEST`.

### 数据库发现 / Database discovery

仅列库时，在独立连接上发送 `HandshakeRequest{catalog_only: true}`，握手和认证信封均省略 `database_id`。启用认证时，在 `AuthRequest` 中提交登录信息或令牌，可读库名在成功的 `AuthResponse.databases` 中返回。关闭认证时，库名直接在 `HandshakeResponse.databases` 中返回。返回目录后连接结束，不获取数据库租约。打开数据库需要另建连接并重新检查权限。

For discovery, use a separate connection with `catalog_only = true` and omit `database_id`. Read `AuthResponse.databases` after successful login or token validation, or `HandshakeResponse.databases` if authentication is disabled. The server then closes the catalog connection. Each database session is authorized independently.

<a id="recovery-after-authentication"></a>

## 认证后恢复 / Recovery after authentication

<a id="中文说明-2"></a>

### 中文说明 / Chinese notes

认证完成后，magic、长度、CRC 或 Protobuf 内容错误不会立即断开连接。解析器会重新搜索 `EDB` magic，并对连续坏帧进行有上限的指数退避。超大帧会在分配 payload 内存前被拒绝。

An authenticated connection is not closed because of a bad magic value,
invalid length, CRC mismatch, malformed Protobuf, or unsupported message.
Instead, the parser returns to a bounded `EDB` magic search and continues.
Request-level errors use the request ID when it was decoded; connection-level
parse errors use request ID zero.

握手或认证失败、连接关闭、不可恢复的 socket 错误以及服务端退出仍会结束会话。

The handshake or authentication failed, the connection closed, the unrecoverable socket error and the service exit will still end the session.

解析器在分配其有效载荷缓冲之前,使用有界缓冲并拒绝大于64 MiB的信封.

The parser uses bounded buffering and rejects envelopes larger than 64 MiB before allocating their payload buffer.

`server.read_timeout` 和 `server.write_timeout` 适用于 TCP 以及 HTTP 。 观察到一个经认证的 TCP 读取超时, 会话仍然开放 。 可恢复的不良帧使用 `TCPServer.Stats` 暴露的指数回放、 限速警告和计数器; 一个有效的帧重排连续错误回放 。

`server.read_timeout` and `server.write_timeout` apply to TCP as well as HTTP. An authenticated TCP read timeout is observed and the session remains open. Recoverable bad frames use bounded exponential backoff, rate-limited warnings, and counters exposed by `TCPServer.Stats`; a valid frame resets the consecutive error backoff.

未认证的连接在认证失败或超时后仍可能关闭。 客户端断开、 致命的套接字错误和服务器关闭也会结束连接 。

Unauthenticated connections may still be closed after authentication failure or timeout. Client disconnects, fatal socket errors, and server shutdown also end a connection.

## Contract source

<a id="中文说明-3"></a>

### 中文说明 / Chinese notes

`proto/eegdb/v1/protocol.proto` 是唯一协议源。修改后应运行 `make sync-python-protocol`，同步 Go/Python binding 和双方共同校验的 golden frames。`eegdb-codec` 只负责数据编解码，不包含传输 schema。

`proto/eegdb/v1/protocol.proto` is the only protocol source. The modification should run `make sync-python-protocol`, sync Go/Python binding and co-validate gold frames. `eegdb-codec` is responsible for data decoding and does not contain transmissions of schema.

[`proto/eegdb/v1/protocol.proto`](../proto/eegdb/v1/protocol.proto)是唯一的TCP API schema源. Go和Python代码必须从中生成,并且不得包含手写的Protobuf线编码器.

[`proto/eegdb/v1/protocol.proto`](../proto/eegdb/v1/protocol.proto) is the only TCP API schema source. Go and Python code must be generated from it and must not contain hand-written Protobuf wire encoders.

`eegdb-codec` 保持运输中和,不包含这一计划。 `BlockCodec` 预留为零 `UNSPECIFIED` ; 显式符号值 `1..7` 映射到代码库的稳定ID `0..6` .  `UNSPECIFIED` 选择 `BlockCodecBalanced` .

`eegdb-codec` remains transport-neutral and does not contain this schema. Protobuf `BlockCodec` reserves zero for `UNSPECIFIED`; explicit enum values `1..7` map to the codec library's stable IDs `0..6`. `UNSPECIFIED` selects `BlockCodecBalanced`.

Buf 从 `proto/eegdb/v1/protocol.proto` 生成同目录的 `protocol_pb2.py`，再由同步脚本复制到 Python 客户端的 `eegdb_client/protocol/v1/protocol_pb2.py`。`go run ./tests/gentcpfixtures` 生成 `tests/testdata/tcp_protobuf_v1/frames.json`，两个仓库逐字节校验协议帧。

Buf generates `protocol_pb2.py` alongside `proto/eegdb/v1/protocol.proto`. The generated Python binding is vendored at `eegdb_client/protocol/v1/protocol_pb2.py` in the sibling Python client repository. `tests/testdata/tcp_protobuf_v1/frames.json` is generated by `go run ./tests/gentcpfixtures` and verified byte-for-byte by both repositories.

修改协议后，重新生成并同步 Python 绑定和测试帧。

After changing the schema, regenerate and synchronize both committed artifacts:

```bash
make sync-python-protocol
```

命令默认为 `../eegdb_client_py`. 。 在其它地方检查时使用 `PYTHON_CLIENT_DIR=/path/to/eegdb_client_py` 。 CI 运行 `make check-python-protocol` , 它比较文件而不更改 Python 仓库 。

The command defaults to `../eegdb_client_py`. Use `PYTHON_CLIENT_DIR=/path/to/eegdb_client_py` when the checkout is elsewhere. CI runs `make check-python-protocol`, which compares the files without changing the Python repository.

<a id="连接流程"></a>

## 连接流程 / Connect Processes

1. 客户端通过 TLS 连接 TCP 端口，并发送带 `database_id` 的 `HandshakeRequest`。<br>Client connects TCP port via TLS and sends `HandshakeRequest` with `database_id`.
2. 服务端返回 `HandshakeResponse`，授权成功后才获取数据库租约。<br>The server returns `HandshakeResponse` and acquires the database lease after authorization.
3. 若 `auth_required=true`，在 TLS TCP 连接上发送 `AuthRequest`。填写 `username` 和 `password`，或单独填写 `access_token`。密码登录成功后从 `AuthResponse.access_token` 取得令牌。<br>When authentication is required, send either username and password or an existing token over TLS TCP. Password login returns a reusable token in `AuthResponse.access_token`.
4. 认证完成后，同一连接的每个请求必须重复相同的 `database_id`。<br>Once authentication is completed, each request for the same connection must repeat the same `database_id`.
5. 客户端按上传、查询或下载流程交换 Envelope。<br>Client exchanges Envelope for upload, query or download process.
6. 客户端发送 `CloseRequest` 或直接关闭 socket；服务端释放数据库租约。<br>Client sends `CloseRequest` or closes the socket directly; service-end release database lease.

握手读取超时为 5 秒。握手后，`server.read_timeout` 和 `server.write_timeout` 控制网络读写。启用认证且配置了正数空闲超时时，服务端单独跟踪每条 TCP 连接的空闲时间。超过 `auth.session_idle_timeout` 后关闭空闲连接并释放数据库租约。其他连接使用同一 token 不会延长本连接的空闲期限。

The handshake read timeout is five seconds. After the handshake, `server.read_timeout` and `server.write_timeout` govern network I/O. With authentication and a positive idle timeout enabled, each TCP connection has its own `auth.session_idle_timeout`. The server closes idle sockets and releases their database leases even when other connections use the same token.

服务端在握手时验证 token，在每次请求前重新检查账户、会话和数据库权限。通过授权的请求（包括心跳）完成后重新计时，执行期间不计为空闲。切换 `database_id` 返回 `ERROR_CODE_INVALID_REQUEST`。无效帧或权限不足的请求不续期。

The server verifies the token at handshake and rechecks account status, session and database grants on every request. Authorized requests, including heartbeats, restart the idle timer on completion. Processing time is excluded. Changing `database_id` returns `ERROR_CODE_INVALID_REQUEST`. Invalid frames and forbidden requests do not renew the session.

<a id="上传流程"></a>

## 上传流程 / Uploading process

```text
CreateStudyRequest
  → WriteBatchRequest（按时间窗口、逐通道重复）
  → WriteEventsRequest（可选）
  → FlushStudyRequest
```

### CreateStudy

`CreateStudyRequest` 包含 `name`、`StudyAttributes attributes`、`repeated ChannelDefinition channels` 和可选的 `SourceFileMetadata source_file`。

`CreateStudyRequest` contains `name`, `StudyAttributes attributes`, `repeated ChannelDefinition channels` and optional `SourceFileMetadata source_file`.

Study ID 由服务端生成，后续写入必须使用响应中的 `study.study_id`。Study 的信号 schema 创建后不可通过普通元数据更新改变。

Study ID is generated by the service, and subsequent writing must use `study.study_id` in the response. Study 's signal schema cannot be updated with normal metadata when created.

### WriteBatch

`WriteBatchRequest` 包含 `study_id`、`channel_id`、`data_type`、`start_index`、`sample_count` 和 `samples_le`。

`WriteBatchRequest` includes `study_id`, `channel_id`, `data_type`, `start_index`, `sample_count` and `samples_le`.

`samples_le` 是与 `data_type` 一致的 little-endian 连续采样：

`samples_le` is a continuous little-endian sample consistent with `data_type`:

| DataType | Go/Python 承载类型<br>Go/Python Load Type | Bytes/sample |
|---|---|---:|
| `DATA_TYPE_INT16` | `int16` / `numpy.int16` | 2 |
| `DATA_TYPE_INT24` | `int32` / `numpy.int32` | 4 |
| `DATA_TYPE_FLOAT32` | `float32` / `numpy.float32` | 4 |
| `DATA_TYPE_FLOAT64` | `float64` / `numpy.float64` | 8 |
| `DATA_TYPE_INT64` | `int64` / `numpy.int64` | 8 |

INT24 使用 int32 容器传输，但有效值必须在 24-bit 有符号范围内。服务端校验采样数量、字节长度、数据类型和通道定义后调用 `db.WriteContinuousBatch`。

INT24 transports in an int32 container, but the validity value must be within a symbol range of 24-bit. The service end verifies the number of samples taken, byte length, data type and channel definition, calling `db.WriteContinuousBatch`.

所有类型都先写 WAL，再进入 MemTable。达到容量阈值、后台 flush、显式 `FlushStudy` 或正常关闭会把数据写成 SSTable。上传客户端应在全部批次和事件成功后显式 flush；收到 `WriteBatchResponse` 只表示该批已被服务端接受并写入热路径。

Write WAL before entering MemTable. Reaching the capacity threshold, backstage flush, visible `FlushStudy`, or normal closes, will write data into SSTable. Uploading client should be visible after all batches and events have been successful, flush; receipt of `WriteBatchResponse` only indicates that the shipment has been accepted by the service and written to the heat path.

### WriteEvents

`WriteEventsRequest` 直接携带 `repeated Event events`，没有 JSON 或自定义 event bytes。事件可包含 type、onset/duration、channel、code、trial、source、confidence 和 attributes。

`WriteEventsRequest` carries `repeated Event events`, no JSON or custom events. Events can include type, inset/duration, chanel, code, trial, source, confidence and attributes.

<a id="查询与下载"></a>

## 查询与下载 / Query and Download

### ReadBatch

1. 下载前发送带 `include_coverage=true` 的 `GetStudyRequest`。每个通道单独返回 `start_index`、`end_index_exclusive`、`valid_count` 及有序的 `spans`。区段由起点和点数表示，空通道的上下界均为 0。Study 的汇总点数不能用于限定其他通道的长度。
2. 原始和压缩批次都设置 `indexed=true`，用 `end_index_exclusive` 指定本次扫描的上限。每次请求的 `sample_count` 在 1 到 65536 之间。响应的 `sample_count` 是有效点数，等于各区段点数之和。空页仍按 `next_index` 前进，直到 `done=true`。未设置扫描上限时，调用方自行确定终点。
3. 读取所有样本和事件后，再发送带 `include_transfer_token=true` 的 `GetStudyRequest`。两次响应的 `transfer_token` 必须一致。若不同，丢弃这次读取，等写入停止后重试。数据库重开也会使令牌失效。

For a consistent download, request coverage before reading samples and events. Use each channel's own ranges, verify the packed sample count against its spans, and advance by the scan cursor even on empty pages. Compare the original transfer token with a fresh token before publishing the file.

`record_start_unix_us` 表示第一个采样点的绝对时刻。已知起点时，事件的 `onset_us` 是 Unix 微秒。未知时，事件时间相对记录起点。文件和信号查询的时间范围始终相对起点。EDF/BDF 的记录时长和每记录样本数分别使用 `data_record_dur_sec` 和通道的 `samples_per_record`。

### ReadCompressedBatch

压缩请求和响应都必须携带 payload_version（当前为 1）。客户端在下载前检查本地库 EEGDBCodecPayloadVersion，服务端在读取样本前拒绝缺失或不匹配的版本。此字段独立于 TCP 协议和 C ABI 版本。

Both request and response require payload_version (currently 1). Check EEGDBCodecPayloadVersion before downloading. The server rejects missing or mismatched versions before reading samples. This version is independent of the TCP protocol and C ABI.

服务端先读取请求窗口，再使用请求的 `BlockCodec` 重编码并返回实际 `sample_count`、`compression_algorithm` 和 `compressed_data`。

The service needs to read the request window first, then use the requested `BlockCodec` recoding and return the actual `sample_count`, `compression_algorithm` and `compressed_data`.

Protobuf `BlockCodec` 的 `1..7` 分别映射 codec 库的稳定 ID `0..6`；`BLOCK_CODEC_UNSPECIFIED` 选择 Balanced。`compression_algorithm` 必须和 payload 一起交给 `eegdb-codec` 解码，不能仅根据请求的 BlockCodec 推断最终算法。

The `1..7` of Protobuf `BlockCodec` maps the stability of the codec library ID `0..6`; `BLOCK_CODEC_UNSPECIFIED` selects Balanced. `compression_algorithm` must be handed over to `eegdb-codec` decode with Payload and cannot extrapolate the final algorithm only on the basis of the requested BlockCodec.

### QueryChannel

时间区间采用左闭右开边界，每端按通道时钟向上取整。降采样的 `spans` 表示实际参与计算的原始样本区间，步长由 `downsample_factor` 给出。末尾不足一组的点不参与计算，起始缺点或中间有缺口时返回错误。重参考只保留所有通道同时有值的位置。

`QueryChannelRequest` 支持二选一的时间范围或样本索引范围，并可请求 physical value 转换、reference channels 重参考、downsample factor 和 method。返回值仍放在 `samples_le`，`physical=true` 时按响应数据类型解析。

`QueryChannelRequest` supports the time range of the binary or sample index range and can request PHysical value conversion, reference changer, downsample factor and method. Return values are still analysed by `samples_le`, `physical=true` for response data type.

<a id="study事件与统计"></a>

### Study、事件与统计 / Study, Events and Statistics

- `ListStudies`、`GetStudy`、`SearchStudies` 返回强类型 `Study`，不返回 SSTable 路径。<br>`ListStudies`, `GetStudy`, `SearchStudies` returns the strong type `Study` and does not return the SSTable path.
- `ReadEvents` 按 `EventFilter` 筛选，按时间及写入顺序返回。设 `page_size` 为 1 到 4096，第一页从 `offset=0` 开始。后续请求沿用相同的 Study 和筛选条件，把响应中的 `next_offset` 和 `transfer_token` 分别作为 `offset` 和 `transfer_token` 传回。仅当 `next_offset=0` 时结束。读取期间 Study 发生修改时，丢弃已读页并重新开始。省略 `page_size` 时一次返回全部匹配事件。<br>`ReadEvents` applies `EventFilter` and orders results by onset, breaking ties by insertion order. Set `page_size` to 1–4096 and begin at `offset=0`. Keep the same study and filter, passing each response’s `next_offset` and `transfer_token` as the next request’s `offset` and `transfer_token`. Stop when `next_offset=0`. Discard partial results and restart if the study changes. Omitting `page_size` requests all matches.
- `WriteEvents` 每批单独确认。检查 `written` 是否等于该批事件数。连接中断后先核对已写事件及重复次数，再补发缺失事件。<br>Check each `WriteEvents` acknowledgement against the batch length. After a disconnect, compare stored events including duplicate counts and send only missing events.
- `Stats` 返回 Study 数、MemTable 状态及被引用 SSTable 的数量和大小。<br>`Stats` returns the number and size of Study, MemTable status and cited SSTable.

完整字段号见下方 Envelope 字段表。

The full field number is shown below in the Envelope field table.

<a id="python-客户端映射"></a>

## Python 客户端映射 / Python Client Map

```text
readers/*
  → SourceFile
  → upload/pipeline.py
  → transport/tcp_client.py
  → EDB/Protobuf frame
```

Python 上传器按共享时间窗口交错发送各通道，混合采样率通道会换算各自的 `start_index` 和批次长度。FLOAT 数据原样上传；压缩和可选 µV 有损量化由服务端 flush SSTable 时统一执行。

The Python uploader staggers the channels by a shared time window, and the mixed sampling rate channel converts the respective `start_index` and batch length. FLOAT data is uploaded as they are; compression and optional μV impairments are performed uniformly on service-level flush SSTable.

客户端下载默认使用服务端解码。`--local-decode` 需要单独安装兼容的 `eegdb_codec` Python 包。

The client downloads the default decoded service-end. `--local-decode` requires a separate and compatible `eegdb_codec` Python package to be installed.

<a id="envelope-字段表"></a>

<a id="research"></a>

## 科研数据 / Research data

默认使用 TLS TCP 8081，无需 HTTP。下表列出 Envelope 请求和响应字段号。操作名是对应请求的枚举值。人员和标注操作需要已认证账户，身份由当前会话提供。

TLS TCP on port 8081 works independently of HTTP. Operations below are request enum values. Identity and annotation operations require a signed-in account.

| 字段 / Fields | 请求 / Request | 操作 / Operations | 权限 / Permission |
|---|---|---|---|
| 80 / 81 | PersonRequest | LOOKUP, LINK, UNLINK, MERGE, DISTINCT, UNDO, HISTORY, STUDIES | admin |
| 82 / 83 | AnnotationRequest | HISTORY, GET, LIST_TASKS, GET_TASK | read |
| 82 / 83 | AnnotationRequest | CREATE, REVISE, PUBLISH, CREATE_TASK, SUBMIT, REVIEW, PUBLISH_CONSENSUS | write |
| 84 / 85 | DatasetRequest | LIST, GET, CHECK | read |
| 84 / 85 | DatasetRequest | FREEZE | write |
| 86 / 87 | DuplicatesRequest | mode = file, signal, both | read |
| 88 / 89 | WindowsRequest | windows, snapshot_id | read |

窗口按请求顺序返回。使用 `idx_start/idx_end` 或 `start_us/end_us` 指定半开区间，每批最多 256 个窗口。省略 `snapshot_id` 读取当前记录。每个通道的 `samples_le` 按 `data_type` 解码，`spans` 标明有效区间。

Windows preserve input order. Supply half-open sample indices or microseconds for up to 256 windows. Omit `snapshot_id` for live data. Decode each channel’s little-endian samples using its data type and spans.

采集元数据使用 `AcquisitionMetadata` 消息。请同时更新服务端和 Python 客户端，旧版 JSON 字节字段已停用。

Upgrade the server and Python client together. Acquisition metadata uses a typed Protobuf message and the former JSON byte fields are reserved.

## Envelope 字段表 / Envelope field table

消息类型由 `Envelope.body` 的 Protobuf `oneof` 字段决定。下表列出 `proto/eegdb/v1/protocol.proto` 中的字段号，帧中不需要额外的消息类型字节。

The Protobuf `oneof` field in `Envelope.body` identifies the message type. The table lists field numbers from `proto/eegdb/v1/protocol.proto`; frames contain no separate message-type byte.

已有字段号不能改名复用或重新分配。新增消息时必须同时更新 schema、Go/Python 生成代码、golden frames 和协议测试。

Existing field numbers cannot be renamed or redistributed. The new message must also update the schema, Go/Python generation code, Goldengrams and protocol tests.

<a id="会话与控制"></a>

### 会话与控制 / Session & Control

| 字段<br>Field | Envelope body | 方向<br>Direction |
|---:|---|---|
| `10` | `handshake_request` | client → server |
| `11` | `handshake_response` | server → client |
| `12` | `auth_request` | client → server |
| `13` | `auth_response` | server → client |
| `14` | `heartbeat_request` | client → server |
| `15` | `heartbeat_response` | server → client |
| `16` | `close_request` | client → server |

### Study catalog

| 字段<br>Field | Envelope body | 方向<br>Direction |
|---:|---|---|
| `20` / `21` | `create_study_request` / `create_study_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |
| `22` / `23` | `list_studies_request` / `list_studies_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |
| `24` / `25` | `get_study_request` / `get_study_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |
| `26` / `27` | `search_studies_request` / `search_studies_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |
| `28` / `29` | `update_study_request` / `update_study_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |
| `30` / `31` | `delete_study_request` / `delete_study_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |

<a id="signal-readwrite"></a>

### 信号读取/写入 / Signal read/write

| 字段<br>Field | Envelope body | 方向<br>Direction |
|---:|---|---|
| `40` / `41` | `write_sample_request` / `write_sample_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |
| `42` / `43` | `write_batch_request` / `write_batch_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |
| `44` / `45` | `read_batch_request` / `read_batch_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |
| `46` / `47` | `read_compressed_batch_request` / `read_compressed_batch_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |
| `48` / `49` | `query_channel_request` / `query_channel_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |
| `50` / `51` | `flush_study_request` / `flush_study_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |

<a id="events统计与错误"></a>

### Events、统计与错误 / Events, Statistics and Errors

| 字段<br>Field | Envelope body | 方向<br>Direction |
|---:|---|---|
| `60` / `61` | `write_events_request` / `write_events_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |
| `62` / `63` | `read_events_request` / `read_events_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |
| `70` / `71` | `stats_request` / `stats_response` | 客户端 — 服务器/ 服务器 — 客户端<br>client → server / server → client |
| `100` | `error_response` | server → client |

<a id="分配规则"></a>

### 分配规则 / Allocation rules

- `Envelope.protocol_version` 当前必须为 `1`。<br>`Envelope.protocol_version` must now be `1`.
- 请求和响应通过 `request_id` 配对，并回显握手选择的 `database_id`。<br>Requesting and responding through `request_id` pairs and replaying the `database_id` selection.
- 新请求/响应优先使用相邻字段号，但不能占用或复用历史字段号。<br>New requests/responses prioritize the use of adjacent field numbers, but cannot occupy or repeat historical field numbers.
- 删除消息时保留对应字段号为 `reserved`，不得赋予不同语义。<br>Keep the corresponding field number `reserved` when deleting messages and do not give different semantics.
- `DataType`、`BlockCodec` 和 `ErrorCode` 的枚举值同样属于线协议契约。<br>The enumeration values of `DataType`, `BlockCodec` and `ErrorCode` also belong to the line agreement.
- 权威定义始终是 [`protocol.proto`](../proto/eegdb/v1/protocol.proto)；本表是阅读索引。<br>The authoritative definition is always [`protocol.proto`](../proto/eegdb/v1/protocol.proto); this table is the reading index.
