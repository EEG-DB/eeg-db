# TCP Message Type Registry

This registry freezes the message type numbers used by EEGDB TCP protocol
versions 1 and 2. Existing numbers must never be reassigned.

## Session and control

| Hex | Name | Direction | Since |
|---:|---|---|---:|
| `0x01` | HandshakeReq | client → server | v1 |
| `0x02` | HandshakeResp | server → client | v1 |
| `0x03` | AuthProof | client → server | v2 |
| `0x04` | AuthResp | server → client | v2 |
| `0x20` | HeartbeatReq | client → server | v1 |
| `0x21` | HeartbeatResp | server → client | v1 |
| `0x30` | Error | both | v1 |
| `0xFF` | Close | both | v1 |

## Write operations

| Hex | Name | Direction | Since |
|---:|---|---|---:|
| `0x10` | WriteSample | client → server | v1 |
| `0x11` | WriteBatch | client → server | v1 |
| `0x12` | CreateStudy | client → server | v1 |
| `0x13` | WriteEvents | client → server | v2 |
| `0x14` | FlushStudy | client → server | v1 |
| `0x54` | WriteEventsJSON | client → server | v2 |

Write acknowledgements use the response payload types associated with the
request and are carried using the currently implemented response message type.
Do not add an implicit response number without updating this registry.

## Study and read operations

| Hex | Name | Direction | Since |
|---:|---|---|---:|
| `0x40` | ListStudiesReq | client → server | v2 |
| `0x41` | ListStudiesResp | server → client | v2 |
| `0x42` | GetStudyReq | client → server | v2 |
| `0x43` | GetStudyResp | server → client | v2 |
| `0x44` | SearchStudiesReq | client → server | v2 |
| `0x45` | SearchStudiesResp | server → client | v2 |
| `0x46` | ReadBatchReq | client → server | v2 |
| `0x47` | ReadBatchResp | server → client | v2 |
| `0x48` | ReadEventsReq | client → server | v2 |
| `0x49` | ReadEventsResp | server → client | v2 |
| `0x4A` | ReadCompressedBatchReq | client → server | v2 |
| `0x4B` | ReadCompressedBatchResp | server → client | v2 |
| `0x4C` | StatsReq | client → server | v2 |
| `0x4D` | StatsResp | server → client | v2 |
| `0x4E` | DeleteStudyReq | client → server | v2 |
| `0x4F` | DeleteStudyResp | server → client | v2 |
| `0x50` | UpdateStudyReq | client → server | v2 |
| `0x51` | UpdateStudyResp | server → client | v2 |
| `0x52` | QueryChannelReq | client → server | v2 |
| `0x53` | QueryChannelResp | server → client | v2 |
| `0x55` | ReadEventsJSONReq | client → server | v2 |
| `0x56` | ReadEventsJSONResp | server → client | v2 |

## Allocation rules

- `0x00` is invalid.
- Existing numbers are permanent, including deprecated messages.
- New request/response pairs should use adjacent numbers when possible.
- Experimental messages require a negotiated protocol version and must not use
  production registry numbers.
- A registry change must include golden fixtures and Go/Python compatibility
  results.
