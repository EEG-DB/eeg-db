# Dataset splits and snapshots

[Documentation](../../../README.en.md#documentation) · [Research](README.md) · [简体中文](../../zh-CN/research/datasets.md)

## TCP Protobuf

Send `DatasetRequest.FREEZE` with explicit splits. Save the snapshot ID, check participant overlap with `CHECK` and read via `WindowsRequest.snapshot_id`.

[Messages and permissions](../reference/tcp-protobuf.md#research)

## HTTP API

Prefix routes with `/api/v1/databases/{databaseID}`. Replace sample identifiers with verified studies and published revisions.

| Method | Path | Purpose |
| --- | --- | --- |
| POST | `/datasets` | Freeze and return manifest (201) |
| GET | `/datasets` | List snapshot metadata |
| GET | `/datasets/{snapshotID}` | Read the manifest |
| GET | `/datasets/{snapshotID}/check` | Check assignments and overlap |
| POST | `/windows` | [Read by snapshot_id](../query-data/README.md) |

## Freeze a version

```json
{
  "name": "sleep",
  "version": "v1",
  "seed": 42,
  "weights": [1, 0, 1],
  "members": [
    {"study_id": "s1", "split": "train", "set_id": "published-set-id", "revision": 1},
    {"study_id": "s2", "split": "test"}
  ]
}
```

## Read errors and recovery

Link each study to a verified person. Within a database, readers can inspect all published versions and writers can freeze a unique name/version pair. Review names, labels, signal revision and attributes before sharing. The example uses an optional published annotation revision. Omit the pair to record an empty label array. Freeze rejects importing or failed Studies and rejects labels created against an older signal revision. Storage exposes explicit snapshot deletion and collection of unreferenced archives.

Send an explicit split for each member. Record the returned snapshot ID and recheck identity assignments before training.

Invalid fields return 400. Unavailable published labels return 404. Unresolved people, cross-split identity, duplicate files or signals, empty studies, conflicting versions and concurrent source changes can produce 409. The synchronous request is limited to 1 MiB, HTTP timeouts and `query.max_read_samples` across members. Only one freeze runs per database (503 when busy). After a timeout list versions before retrying.

Use the snapshot ID for repeatable reads. Keep required events and quality records separately. Protect the entire deployment with coordinated backups.

Use a fresh database for Storage schema 8. A missing snapshot or member returns HTTP 404 or TCP `NOT_FOUND`. A damaged manifest or a missing or mismatched archive for an existing snapshot returns HTTP 409 or TCP `CONFLICT`. Read limits include gaps and return HTTP 413 or TCP `LIMIT_EXCEEDED` when exceeded. Freeze also rejects importing or failed Studies and rejects annotation revisions created against an older signal revision.

[HTTP](../reference/http-api.md) · [TCP](../reference/tcp-protobuf.md#research)
