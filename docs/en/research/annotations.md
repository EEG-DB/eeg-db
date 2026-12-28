# Annotation revisions and blinded review

[Documentation](../../../README.en.md#documentation) · [Research](README.md) · [简体中文](../../zh-CN/research/annotations.md)

## TCP Protobuf

Use `AnnotationRequest` with `CREATE → REVISE → PUBLISH` for personal revisions. For blinded scoring follow `CREATE_TASK → SUBMIT → REVIEW → PUBLISH_CONSENSUS` with individually authenticated sessions.

[Messages and permissions](../reference/tcp-protobuf.md#research)

## HTTP API

Use paths relative to `/api/v1/databases/{databaseID}/studies/{studyID}`. Sign in with write access for updates.

## Personal revisions

Use the study-relative routes with authenticated accounts. Only owners can edit drafts. Other readers, including administrators, see only published revisions. Each saved revision stores its source `signal_revision`. A later signal write leaves the annotation readable but blocks freezing until it is reviewed and saved against the current signal. Protect files and backups against unauthorized access.

Create with `name` and a `labels` array. HTTP and TCP accept a layer defining scope, modes and vocabulary. Use a nonempty label and nonnegative relative microseconds with equal endpoints for a point or a half-open interval. Choose at most one of `channel_id`, `channel_ids` and `derivations`. Derived leads carry versioned inputs and weights. Preserve unique label IDs on edits. Confidence ranges from zero to one. Notes use `attributes.description`. An empty array records a review with no labels.

List versions by optional set ID. Read an explicit revision or the latest visible one. Creation returns revision 1. Append a full snapshot with `base_revision`. A stale base returns 409 and invisible sets return 404. Publish the latest draft and pin its exact revision in datasets. Request bodies are limited to 8 MiB.

| Method | Path | Request and response |
| --- | --- | --- |
| POST | `/annotation-sets` | Send `{"name":"Sleep","labels":[{"label":"N2","start_us":0,"end_us":30000000}]}`. Expect 201, `set_id` and revision 1. |
| GET | `/annotation-sets?set_id=...` | List version metadata. Omit the set ID for all visible versions. |
| GET | `/annotation-sets/{setID}?revision=1` | Read a revision and its labels. Omit the revision for the latest visible version. |
| POST | `/annotation-sets/{setID}/revisions` | Append an immutable snapshot with `{"base_revision":1,"labels":[]}`. Expect 201. |
| POST | `/annotation-sets/{setID}/publish` | Publish the latest draft with `{"revision":2}`. Check `published_at`. |

## Blind review

| Method | Path | Input or result |
| --- | --- | --- |
| POST | `/annotation-tasks` | Send `{"name":"Review","annotators":["ann-one","ann-two"]}` and retain `task_id`. |
| GET | `/annotation-tasks` | List visible tasks and states. |
| GET | `/annotation-tasks/{taskID}` | Read task details, visible submissions and consensus references. |
| POST | `/annotation-tasks/{taskID}/submit` | Submit `{"labels":[]}` or populated labels once. |
| POST | `/annotation-tasks/{taskID}/review` | Send a reason and complete consensus, e.g. `{"note":"No intervals after review","labels":[]}`. |
| POST | `/annotation-tasks/{taskID}/publish` | Publish without a body. Consensus contains only agreed labels at revision 1. |

The task creator reviews at least two other writers. In `collecting` each participant submits once and sees only their own labels. The reviewer can track completion. In `ready` the reviewer compares submissions and supplies a reason and full consensus. The decision locks at `reviewed`. Publishing exposes immutable consensus revision 1 and keeps individual submissions private. Use a separate task for corrections. Public labels, events and quality records remain visible during blinding.

[HTTP](../reference/http-api.md) · [TCP](../reference/tcp-protobuf.md#research)
