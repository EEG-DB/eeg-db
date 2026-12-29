# TCP Protobuf v1

[Documentation](../../../README.en.md#documentation) · [Reference](README.md) · [简体中文](../../zh-CN/reference/tcp-protobuf.md)

[TCP guide](../tcp-protocol/README.md) · [Run a client](../clients/README.md)

The tables below describe wire types and message tags. Use the [golden frames](../../../tests/testdata/tcp_protobuf_v1/README.en.md) to verify your client.

[Schema](../../../proto/eegdb/v1/protocol.proto) · [Golden frames](../../../tests/testdata/tcp_protobuf_v1/frames.json)

```text
"EDB" (3 bytes) | uint32 LE length | Envelope (length bytes) | uint32 LE CRC32C
CRC32C = Castagnoli(magic || encoded_length || serialized_envelope)
```

Create and read studies with `modalities`, `first_sample`, `measurement_time` and `geometry` directly on the study. Each `ChannelDefinition` carries `location`, `coil_type` and `bad`. Represent undefined coordinates with a `Coordinate` whose `value` is unset. The previous nested field numbers are reserved. Upgrade clients and servers together to avoid losing spatial information.

## Frame and session

Validate the envelope length (1 byte to 64 MiB) before allocation. Compute CRC32C over the exact incoming header and payload. Set protocol version 1, correlate requests by ID and select one body from the table.

Handshake over TLS within five seconds. Repeat the database ID on every request. If authentication is required, supply either credentials or a token. The server rechecks authorization on each request. For a one-shot catalog connection, set `catalog_only` without a database ID. Read the authorized names from the auth response or, when authentication is disabled, the handshake. Normal connections release their lease on close. Authorized heartbeats refresh a positive per-connection idle timeout. Zero disables it. I/O timeouts are independent. Recoverable frame errors after authentication trigger a bounded search for magic and backoff.

## Upload and download

Use the returned study ID and send contiguous typed little-endian batches. Check every sample and event acknowledgement before retrying. Request coverage first. Read each channel with indexed half-open bounds and unpack by span. Advance with `next_index` even across empty pages until `done`. Compressed requests and responses require payload version 1. Decode the returned algorithm, type and count independently of decoder ABI. Page through events from offset zero with 1–4096 events per page. Echo the event transfer token and advance by `next_offset` until it is zero. Request the transfer token again and repeat the download if it changed.

Study creation and retrieval include `subject_id` and `patient_id`. Omit either identifier on update to preserve it or send an empty string to clear it. Attributes replace the entire attribute set. These fields are visible to database readers and do not establish person assignments.

| Type | LE container | Bytes |
| --- | --- | ---: |
| INT16 | int16 | 2 |
| INT24 | int32, −8388608…8388607 | 4 |
| FLOAT32 | float32 | 4 |
| FLOAT64 | float64 | 8 |
| INT64 | int64 | 8 |

## Channel query

Choose one pair of bounds in `QueryChannelRequest`, either sample indices or relative microseconds. Set `physical` to request calibration. The response includes type, unit, count, spans and little-endian values. Read the source channels for referencing or downsampling in Studio.

<a id="research"></a>

## Research operations

TCP supports layer definitions for annotation sets and requires explicit dataset splits. `Study.ingest_state` is updated through `UpdateStudyRequest` and accepts `importing`, `ready` or `failed` with an optional error detail. `AnnotationVersion.signal_revision` reports the signal revision used when saving labels. `Study` exposes import state through TCP, while signal revision is available in the Storage metadata API. Refer to the linked research guides for visibility and validation rules. See [testing](../internals/testing.md) for schema generation and Studio interoperability.

| Fields | Request | Operations | Permission |
| --- | --- | --- | --- |
| 80 / 81 | PersonRequest | LOOKUP | read |
| 80 / 81 | PersonRequest | LINK, UNLINK, MERGE, DISTINCT, UNDO, HISTORY, STUDIES | admin |
| 82 / 83 | AnnotationRequest | HISTORY, GET, LIST_TASKS, GET_TASK | read |
| 82 / 83 | AnnotationRequest | CREATE, REVISE, PUBLISH, CREATE_TASK, SUBMIT, REVIEW, PUBLISH_CONSENSUS | write |
| 84 / 85 | DatasetRequest | LIST, GET, CHECK | read |
| 84 / 85 | DatasetRequest | FREEZE | write |
| 86 / 87 | DuplicatesRequest | mode = file, signal, both | read |
| 88 / 89 | WindowsRequest | windows, snapshot_id | read |

[People](../research/people.md) · [Labels](../research/annotations.md) · [Splits](../research/datasets.md) · [Duplicates](../research/duplicates.md) · [Windows](../query-data/README.md)

## Envelope.body

| Tag | Field | Message |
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

[Upload](../write-data/README.md)
