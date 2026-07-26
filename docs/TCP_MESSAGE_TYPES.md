# TCP Message Type Registry

This registry freezes the message type numbers used by EEGDB TCP protocol
versions 1 and 2. Existing numbers must never be reassigned.

## Session and control

| Hex | Name | Direction | Since |
|---:|---|---|---:|
| `0x01` | HandshakeReq | client â†?server | v1 |
| `0x02` | HandshakeResp | server â†?client | v1 |
| `0x03` | AuthProof | client â†?server | v1 |
| `0x04` | AuthResp | server â†?client | v1 |
| `0x20` | HeartbeatReq | client â†?server | v1 |
| `0x21` | HeartbeatResp | server â†?client | v1 |
| `0x30` | Error | both | v1 |
| `0xFF` | Close | both | v1 |

## Write operations

| Hex | Name | Direction | Since |
|---:|---|---|---:|
| `0x10` | WriteSample | client â†?server | v1 |
| `0x11` | WriteBatch | client â†?server | v1 |
| `0x12` | CreateStudy | client â†?server | v1 |
| `0x13` | WriteEvents | client â†?server | v1 |
| `0x14` | FlushStudy | client â†?server | v1 |
| `0x54` | WriteEventsJSON | client â†?server | v1 |

Write acknowledgements use the response payload types associated with the
request and are carried using the currently implemented response message type.
Do not add an implicit response number without updating this registry.

## Study and read operations

| Hex | Name | Direction | Since |
|---:|---|---|---:|
| `0x40` | ListStudiesReq | client â†?server | v1 |
| `0x41` | ListStudiesResp | server â†?client | v1 |
| `0x42` | GetStudyReq | client â†?server | v1 |
| `0x43` | GetStudyResp | server â†?client | v1 |
| `0x44` | SearchStudiesReq | client â†?server | v1 |
| `0x45` | SearchStudiesResp | server â†?client | v1 |
| `0x46` | ReadBatchReq | client â†?server | v1 |
| `0x47` | ReadBatchResp | server â†?client | v1 |
| `0x48` | ReadEventsReq | client â†?server | v1 |
| `0x49` | ReadEventsResp | server â†?client | v1 |
| `0x4A` | ReadCompressedBatchReq | client â†?server | v1 |
| `0x4B` | ReadCompressedBatchResp | server â†?client | v1 |
| `0x4C` | StatsReq | client â†?server | v1 |
| `0x4D` | StatsResp | server â†?client | v1 |
| `0x4E` | DeleteStudyReq | client â†?server | v1 |
| `0x4F` | DeleteStudyResp | server â†?client | v1 |
| `0x50` | UpdateStudyReq | client â†?server | v1 |
| `0x51` | UpdateStudyResp | server â†?client | v1 |
| `0x52` | QueryChannelReq | client â†?server | v1 |
| `0x53` | QueryChannelResp | server â†?client | v1 |
| `0x55` | ReadEventsJSONReq | client â†?server | v1 |
| `0x56` | ReadEventsJSONResp | server â†?client | v1 |

## Allocation rules

- `0x00` is invalid.
- Existing numbers are permanent, including deprecated messages.
- New request/response pairs should use adjacent numbers when possible.
- Experimental messages require a negotiated protocol version and must not use
  production registry numbers.
- A registry change must include golden fixtures and Go/Python compatibility
  results.
