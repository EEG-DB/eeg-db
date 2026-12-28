# Identity registration and review

[Documentation](../../../README.en.md#documentation) · [Research](README.md) · [简体中文](../../zh-CN/research/people.md)

## TCP Protobuf

Use `PersonRequest.LOOKUP` to inspect one assignment. Administrators can `LINK` verified sources and use `HISTORY` to review corrections.

[Messages and permissions](../reference/tcp-protobuf.md#research)

## HTTP API

Under `/api/v1/databases/{databaseID}` use GET or POST on `/studies/{studyID}/person`. Example POST body: `{"issuer":"hospital-a/mpi","identifier":"000123","match_hint":"opaque-candidate-key"}`. Keep identifiers out of URLs.

## Register and look up

Mutation endpoints require an authenticated global administrator. Lookup is available to read and write accounts with a database-scoped pseudonym. Scope requests to `/api/v1/databases/{databaseID}`. Register after upload using a verified issuer and identifier in the POST body. Case and leading zeros matter. Use `use_patient_id` only with a verified namespace. An issuer/identifier pair identifies one person across databases. The registry retains keyed digests. An optional opaque match hint supports review at registration and cannot merge people automatically.

## Review and correct

Read the assignment to distinguish `unassigned`, `linked` and `needs_review`. Repeating the same link is idempotent. A conflicting assignment returns 409. Mark candidates distinct or merge after manual verification, preserving the first person ID. Keep cleartext identifiers out of reasons and URLs. Inspect history, undo a merge by ID or unlink a misassigned study using its expected person ID and a reason. Study deletion preserves registration history. Recheck frozen datasets after corrections.

- Send `person_id`, `other_id` and a reason to `POST /persons/merge` or `POST /persons/distinct` after manual verification.
- Inspect `GET /persons/{personID}/history` and reverse a merge with `POST /persons/merges/{mergeID}/undo`.
- For a single correction use `POST /studies/{studyID}/person/unlink` with the expected person ID and reason. Verify the source identifier before linking again.

Storage scopes shared Catalog assignments by persistent database ID. Use `backup-all` and `restore-all` for coordinated recovery. Keep credentials and TLS material separately.

[HTTP](../reference/http-api.md) · [TCP](../reference/tcp-protobuf.md#research)
