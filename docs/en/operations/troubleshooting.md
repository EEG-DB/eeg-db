# Troubleshooting

[Documentation](../../../README.en.md#documentation) · [Operations](README.md) · [简体中文](../../zh-CN/operations/troubleshooting.md)

| Symptom | Check | Action |
| --- | --- | --- |
| Empty database | Working directory, configuration, data root and database name | Verify `database list` before writing |
| Open failed | Owner, permissions and schema | Stop other owners and preserve the original |
| TCP connection fails | `tcp_enabled`, port 8081, IP grants and certificate name | Inspect logs and [TLS](../security/tls.md) |
| Request rejected after handshake | `database_id`, authentication, grants and task role | Match the request ID with [ErrorResponse](../tcp-protocol/errors.md) || TCP works but HTTPS fails | HTTP switch, port and IP list | Restart and check `/health` |
| Certificate rejected | Hostname, CA, chain and expiry | Verify the public CA through a trusted channel |
| HTTP 401 / 403 | Session, grants and task role | Sign in again and inspect permissions |
| Missing labels | Study, set and revision | Use a published version for other users |
| HTTP 409 | Revision, ingest state, assignment or archive | Inspect the conflict and preserve damaged archives for recovery |
| HTTP 413 / 429 | Payload, sample budget or concurrency | Split windows and correlate slow operations by request ID |
| Unexpected values or length | Units, calibration, rate and spans | Distinguish gaps from recorded zeros |

Use request IDs to correlate failures without disclosing credentials or identity data. Start with configuration and directory ownership, then TLS, grants, request limits and data selection. Preserve original files on integrity errors.

[Logs](observability.md)
