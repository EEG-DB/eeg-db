# Configuration and limits

[Documentation](../../../README.en.md#documentation) · [Reference](README.md) · [简体中文](../../zh-CN/reference/configuration.md)

Use the [example file](../../../config.example.yaml) for exact keys. Copy it into an isolated test directory, restart after edits and verify listeners.

| Key | Verification |
| --- | --- |
| server.http_enabled | Verify HTTPS /health with the trusted CA |
| server.allowed_ips | Test both transports. An empty list admits all IPs |
| storage.data_dir | Verify database list and backup paths |
| query.max_samples | Sum requested widths times channel counts |
| query.max_concurrent | Compare busy responses with concurrent requests |

[Resource controls](../deploy/README.md) · [Diagnostics](../operations/observability.md)
