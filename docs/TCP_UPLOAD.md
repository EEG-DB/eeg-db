# TCP Upload and Download Protocol

本文说明当前 EEGDB Protobuf TCP v1 的上传和下载流程。FIF、CDT 等格式由 Python 客户端解析，服务端接收强类型采样批次。完整 schema 以 [`proto/eegdb/v1/protocol.proto`](../proto/eegdb/v1/protocol.proto) 为准。

旧版 `msg_type + 手写二进制/JSON payload` 协议已经移除，也没有兼容模式。

## 连接流程

1. 客户端通过 TLS 连接 TCP 端口，并发送带 `database_id` 的 `HandshakeRequest`。
2. 服务端获取该数据库租约，返回 `HandshakeResponse`。
3. 若 `auth_required=true`，客户端先通过全局 HTTPS `/api/v1/auth/login` 取得短期 token，再发送 `AuthRequest.access_token`。
4. 认证完成后，同一连接的每个请求必须重复相同的 `database_id`。
5. 客户端按上传、查询或下载流程交换 Envelope。
6. 客户端发送 `CloseRequest` 或直接关闭 socket；服务端释放数据库租约。

握手读取超时固定为 5 秒。握手后使用 `server.read_timeout` 和 `server.write_timeout`。切换 `database_id` 会返回 `ERROR_CODE_INVALID_REQUEST`，但不会切换会话所持有的数据库。token 标识全局用户，握手时按目标数据库读取当前 read/write 授权；无授权、过期或账户已禁用时认证失败，admin 可连接任意数据库。

## 帧格式

```text
+----------+------------------+----------------+------------------+
| Magic    | Envelope length  | Envelope       | CRC32C           |
| "EDB" 3B | uint32 LE 4B     | N bytes        | uint32 LE 4B     |
+----------+------------------+----------------+------------------+
```

- 长度只计算序列化后的 Protobuf `Envelope`，合法范围为 1 byte 到 64 MiB。
- CRC32C 使用 Castagnoli polynomial，覆盖 `Magic || encoded_length || Envelope`。
- `Envelope.protocol_version` 当前固定为 `1`。
- `Envelope.request_id` 用于请求/响应配对。
- 消息类型来自 `Envelope.body` 的 `oneof`，不存在独立 `msg_type` 字节。

认证后的畸形帧属于可恢复错误。服务端返回 `ERROR_CODE_INVALID_FRAME`，重新搜索 `EDB` magic，并使用有上限的指数退避；合法帧会重置连续错误计数。

## 上传流程

```text
CreateStudyRequest
  → WriteBatchRequest（按时间窗口、逐通道重复）
  → WriteEventsRequest（可选）
  → FlushStudyRequest
```

### CreateStudy

`CreateStudyRequest` 包含 `name`、`StudyAttributes attributes`、`repeated ChannelDefinition channels` 和可选的 `SourceFileMetadata source_file`。

Study ID 由服务端生成，后续写入必须使用响应中的 `study.study_id`。Study 的信号 schema 创建后不可通过普通元数据更新改变。

### WriteBatch

`WriteBatchRequest` 包含 `study_id`、`channel_id`、`data_type`、`start_index`、`sample_count` 和 `samples_le`。

`samples_le` 是与 `data_type` 一致的 little-endian 连续采样：

| DataType | Go/Python 承载类型 | Bytes/sample |
|---|---|---:|
| `DATA_TYPE_INT16` | `int16` / `numpy.int16` | 2 |
| `DATA_TYPE_INT24` | `int32` / `numpy.int32` | 4 |
| `DATA_TYPE_FLOAT32` | `float32` / `numpy.float32` | 4 |
| `DATA_TYPE_FLOAT64` | `float64` / `numpy.float64` | 8 |
| `DATA_TYPE_INT64` | `int64` / `numpy.int64` | 8 |

INT24 使用 int32 容器传输，但有效值必须在 24-bit 有符号范围内。服务端校验采样数量、字节长度、数据类型和通道定义后调用 `db.WriteContinuousBatch`。

所有类型都先写 WAL，再进入 MemTable。达到容量阈值、后台 flush、显式 `FlushStudy` 或正常关闭会把数据写成 SSTable。上传客户端应在全部批次和事件成功后显式 flush；收到 `WriteBatchResponse` 只表示该批已被服务端接受并写入热路径。

### WriteEvents

`WriteEventsRequest` 直接携带 `repeated Event events`，没有 JSON 或自定义 event bytes。事件可包含 type、onset/duration、channel、code、trial、source、confidence 和 attributes。

## 查询与下载

### ReadBatch

`ReadBatchRequest` 按 `study_id/channel_id/data_type/start_index/sample_count` 读取原始 little-endian 采样，单次 `sample_count` 上限为 65536。客户端通常循环分批读取直到返回数量小于请求数量或达到 Study 末尾。

### ReadCompressedBatch

服务端先读取请求窗口，再使用请求的 `BlockCodec` 重编码并返回实际 `sample_count`、`compression_algorithm` 和 `compressed_data`。

Protobuf `BlockCodec` 的 `1..5` 分别映射 codec 库的稳定 ID `0..4`；`BLOCK_CODEC_UNSPECIFIED` 选择 Best。`compression_algorithm` 必须和 payload 一起交给 `eegdb-codec` 解码，不能仅根据请求的 BlockCodec 推断最终算法。

### QueryChannel

`QueryChannelRequest` 支持二选一的时间范围或样本索引范围，并可请求 physical value 转换、reference channels 重参考、downsample factor 和 method。返回值仍放在 `samples_le`，`physical=true` 时按响应数据类型解析。

### Study、事件与统计

- `ListStudies`、`GetStudy`、`SearchStudies` 返回强类型 `Study`，不返回 SSTable 路径。
- `ReadEvents` 使用强类型 `EventFilter` 过滤事件。
- `Stats` 返回 Study 数、MemTable 状态及被引用 SSTable 的数量和大小。

完整 Envelope 字段号索引见 [TCP_MESSAGE_TYPES.md](TCP_MESSAGE_TYPES.md)。

## Python 客户端映射

```text
readers/*
  → SourceFile
  → upload/pipeline.py
  → transport/tcp_client.py
  → EDB/Protobuf frame
```

Python 上传器按共享时间窗口交错发送各通道，混合采样率通道会换算各自的 `start_index` 和批次长度。FLOAT 数据原样上传；压缩和可选 µV 有损量化由服务端 flush SSTable 时统一执行。

本地压缩下载解码需要安装 `eegdb-codec` Python wheel，或设置 `EEGDB_CODEC_LIB` 指向未打包的共享库。

## 修改协议后的同步步骤

```bash
make sync-python-protocol
make test-protocol
```

前者重新生成 Go/Python binding 和 golden frames，并同步到兄弟 Python 仓库；CI 中 `make check-python-protocol` 只检查同步状态，不修改 Python 仓库。
