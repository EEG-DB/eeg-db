# TCP Upload Protocol (Python Client)

This document describes the binary TCP protocol for high-throughput EEG data upload.
FIF/CDT files should be parsed on the Python client; the server accepts typed sample batches.

## Connection Flow

1. **Handshake** (`0x01`) — protocol version negotiation
2. **CreateStudy** (`0x12`) — register channel definitions
3. **WriteBatch** (`0x11`) — stream samples per channel
4. **WriteEvents** (`0x13`) — optional annotations
5. **FlushStudy** (`0x14`) — force memtable → SSTable flush
6. **Close** (`0xFF`) — graceful disconnect

## Frame Format

```
Length(4 LE) + ProtobufEnvelope
Envelope fields: version(1)=2, msg_type(2)=uint8, payload(4)=bytes
```

Legacy Magic/CRC framing is no longer used.
## Message Types

| Type | Name | Direction |
|------|------|-----------|
| `0x01` | HandshakeReq | C→S |
| `0x02` | HandshakeResp | S→C |
| `0x10` | WriteSample | C→S |
| `0x11` | WriteBatch | C→S |
| `0x12` | CreateStudy | C→S / S→C |
| `0x13` | WriteEvents | C→S |
| `0x14` | FlushStudy | C→S |
| `0x20` | HeartbeatReq | C→S |
| `0x21` | HeartbeatResp | S→C |
| `0x40` | ListStudiesReq | C→S |
| `0x41` | ListStudiesResp | S→C |
| `0x42` | GetStudyReq | C→S |
| `0x43` | GetStudyResp | S→C |
| `0x44` | SearchStudiesReq | C→S |
| `0x45` | SearchStudiesResp | S→C |
| `0x46` | ReadBatchReq | C→S |
| `0x47` | ReadBatchResp | S→C |
| `0x48` | ReadEventsReq | C→S |
| `0x49` | ReadEventsResp | S→C |
| `0x30` | Error | S→C |
| `0xFF` | Close | either |

Protocol version **2** adds query/download messages. Version **1** upload-only clients remain accepted.

## WriteBatch data_type

| Value | Type | Bytes/sample |
|-------|------|--------------|
| `0x01` | INT16 | 2 |
| `0x02` | INT24 | 4 |
| `0x03` | FLOAT32 | 4 |
| `0x04` | FLOAT64 | 8 |
| `0x05` | INT64 | 8 |

Payload: `[study_id_len:1][study_id][channel_id:2][data_type:1][start_index:8][sample_count:4][data...]`

FLOAT32 values are IEEE754 little-endian (`struct.pack('<f', x)` in Python).

## CreateStudy

Request: `[name_len:1][name][channels_json_len:4][channels_json][attrs_json_len:4][attrs_json][source_file_json_len:4][source_file_json]`

`channels_json` is a JSON array of channel definitions matching `common.ChannelDef` fields:
`channel_id`, `label`, `sample_rate`, `data_type`, `physical_min`, `physical_max`, etc.

`attrs_json` is optional (length `0` for legacy clients). When present it is a JSON object
matching `common.StudyAttrs` (`lab`, `paradigm`, `device_type`, ...).

`source_file_json` is optional (length `0` for legacy clients). When present it is a JSON
object matching `common.SourceFileMetadata`; FIF/CDT clients should compute and send this
metadata before streaming converted samples:

```json
{
  "original_name": "sample_eeg.fif",
  "source_uri": "file:///data/sample_eeg.fif",
  "format": "fif",
  "sha256": "<hex sha256 of original source file>",
  "size_bytes": 123456,
  "imported_by": "python-uploader",
  "software_version": "eegdb-uploader-1.2.3"
}
```

The server stores `source_file` on the Study and includes it in `create_study` audit records.
If `imported_at` or `software_version` are omitted, the server fills reasonable defaults.

MemTable flush for TCP streams uses the same block codec, lossy codec, and block duration as
EDF import (`import_block_codec`, `import_lossy_codec`, `import_max_block_duration_ms`).
Typed WriteBatch data accumulates in the memtable (like INT16 and ImportEDF) and is flushed on
`FlushStudy`, memtable full, periodic flush, or server close — not after every batch.

Response (same msg type `0x12`): `[study_id_len:1][study_id]`

## WriteEvents

Payload: `[study_id_len:1][study_id][event_bytes_len:4][event_bytes]`

Each event (little-endian):

```
onset int64 | duration int64 | channel_id uint16 | code_len uint16 | code | desc_len uint16 | desc
```

## Python Mapping (MNE/FIF)

| MNE content | TCP |
|-------------|-----|
| Raw EEG float (µV) | WriteBatch `0x03` FLOAT32 |
| Digital int16 ADC | WriteBatch `0x01` INT16 |
| Annotations | WriteEvents `0x13` |

## Notes

- INT16 and non-INT16 typed batches use WAL. Data stays in memtable until `FlushStudy` (or
  memtable full / close); call `FlushStudy` after the upload stream so SSTables are durable.
  If a request fails mid-stream, reconnect and retry from the last acknowledged index.
- WAL records include CRC32 checksums; older byte-sum records remain readable for compatibility.
- Study ID is server-assigned via CreateStudy; do not reuse IDs across sessions.

## Query / Download (v2)

### ListStudies (`0x40` / `0x41`)

Request: empty payload.

Response: `[json_len:4][json]` where JSON is `{"studies":[{study_id,name,num_samples,num_channels,created_at,attributes,...}]}`.

### GetStudy (`0x42` / `0x43`)

Request: `[study_id_len:1][study_id]`

Response: `[json_len:4][json]` — full `common.Study` JSON (without SSTable paths or inline events).

## Compressed Download + Local Decode

Protocol v2 also supports downloading compressed batches for Python-side decode:

| Msg | Direction | Purpose |
|-----|-----------|---------|
| `0x4A` | client → server | `ReadCompressedBatchReq` |
| `0x4B` | server → client | `ReadCompressedBatchResp` |

Request payload:

```text
[study_id_len:1][study_id:N]
[channel_id:2][data_type:1][start_index:8][sample_count:4][codec:1]
```

`codec` is the block codec selector used by Go:

| Value | Codec |
|-------|-------|
| `0` | lz4 |
| `1` | zstd |
| `2` | flac |
| `3` | wavpack |
| `4` | best |

Response payload:

```text
[study_id_len:1][study_id:N]
[channel_id:2][data_type:1][start_index:8][sample_count:4]
[algo:1][payload_len:4][compressed_payload:N]
```

Python clients can decode `compressed_payload` locally through the optional
`eegdb-codec` native read codec:

```bash
git clone git@github.com:eegdb/eegdb-codec.git
cd eegdb-codec
make codec-wheel
python -m pip install dist/python/eegdb_codec-*.whl
```

Set `EEGDB_CODEC_LIB` only when loading an unpackaged shared library directly.

### SearchStudies (`0x44` / `0x45`)

Request: `[json_len:4][attrs_json]` — flat string map (AND semantics), same as HTTP `/search`.

Response: same shape as ListStudiesResp.

### ReadBatch (`0x46` / `0x47`)

Request header (no sample data): same as WriteBatch header  
`[study_id_len:1][study_id][channel_id:2][data_type:1][start_index:8][sample_count:4]`

Response payload: identical to WriteBatch (includes sample bytes). Max `sample_count` = 65536.

### ReadEvents (`0x48` / `0x49`)

Request: `[study_id_len:1][study_id][filter_json_len:4][filter_json]`

Optional filter JSON: `{"start_us":0,"end_us":0,"channel_id":null,"code_prefix":""}`

Response: event bytes (same encoding as WriteEvents body, without study id prefix).
