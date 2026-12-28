# Resume an upload

[Documentation](../../../README.en.md#documentation) · [Write signals and events](README.md) · [简体中文](../../zh-CN/write-data/resumable-upload.md)

Suppose a 256 Hz channel has two 256-sample batches and the second acknowledgement was lost. Reconnect to the original database before retrying.

1. Send `GetStudyRequest` with the original Study ID and `include_coverage=true`. Verify source and channel definitions.
2. For `[0,512)` verify content before overwriting. For `[0,256)` resume `importing` and continue at 256.
3. Reconcile events separately to prevent duplicates. Record failures with `failed` and `ingest_error`.
4. After flushing verify each channel against expected coverage, preserving real gaps. Recheck annotation revisions after signal changes.
