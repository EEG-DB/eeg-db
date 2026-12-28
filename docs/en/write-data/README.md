# Write signals and events

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/write-data/README.md)

Use a [TCP session](../tcp-protocol/handshake.md) with write access. Try the [example clients](../clients/README.md) first.

| Message | Verification |
| --- | --- |
| `CreateStudyRequest` | Verify channels, rates and calibration. Save `study.study_id` |
| `UpdateStudyRequest` | Set `ingest_state` to `importing` before a multi-batch import |
| `WriteBatchRequest` | Set start, type, count and `samples_le` per channel. Verify `written` |
| `WriteEventsRequest` | Send events separately and verify count |
| `FlushStudyRequest` | Flush and verify coverage before updating to `ready` |

## Batches and events

Each `WriteBatchRequest` represents contiguous samples on one channel. If 256 samples start at zero and 20 are missing, resume at 276. Set `sample_count` to the actual count. INT24 uses four bytes per sample.

Append acquisition events separately in `WriteEventsRequest.events`. Subtract the recording origin from acquisition-clock `onset_us` before comparing it with a relative time window. Reconcile stored events with `ReadEventsRequest` after reconnecting.

## Interrupted upload

Keep the server-issued study ID and per-channel progress. On reconnect inspect coverage before retrying and check appended events separately. Use TCP for explicit ingest-state transitions. Verify both the visible samples and their positions.

[Model](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/en/concepts/data-model.md)
- [Resume an upload](resumable-upload.md)
