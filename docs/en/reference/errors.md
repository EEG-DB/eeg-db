# HTTP errors

[Documentation](../../../README.en.md#documentation) · [Reference](README.md) · [简体中文](../../zh-CN/reference/errors.md)

Record `X-Request-ID`, database and time. Exclude authorization headers.

| HTTP | Action |
| --- | --- |
| 400 | Check fields, sample type and bounds |
| 401 / 403 | Check credentials, database grants and task roles |
| 404 | Confirm database and visible version |
| 409 | Inspect the latest revision and state before retrying |
| 413 / 429 | Reduce payload or concurrency |

[Troubleshooting](../operations/troubleshooting.md)
