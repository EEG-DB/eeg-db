# Maintenance

[Documentation](../../README.en.md#documentation) · [简体中文](../zh-CN/contributing.md)

Link chapters from both project READMEs and articles from their chapter. Keep paths and code blocks identical. Run `python3 scripts/check_docs.py --examples` from the repository root before committing.

Review examples before execution. The checker starts a temporary TCP and HTTPS server using Go, CGO, Bash, curl and Python 3. It also verifies routes and TCP fields.

Install dependencies from `examples/tcp/python/requirements.txt` first.

| Old path | New location |
| --- | --- |
| `docs/README.md` | [README.en.md](../../README.en.md) |
| `docs/API.md` | [reference/http-api.md](reference/http-api.md) |
| `docs/TCP_PROTOBUF_V1.md` | [reference/tcp-protobuf.md](reference/tcp-protobuf.md) |
| `docs/ARCHITECTURE.md` | [internals/architecture.md](internals/architecture.md) |
| `docs/TESTING.md` | [internals/testing.md](internals/testing.md) |
| `docs/TLS.md` | [security/tls.md](security/tls.md) |
| `docs/operations/deploy.md` | [deploy/README.md](deploy/README.md) |
| `docs/operations/access.md` | [security/access.md](security/access.md) |
| `docs/operations/cli.md` | [manage/README.md](manage/README.md) |
| `docs/operations/backup.md` | [operations/backup.md](operations/backup.md) |
| `docs/operations/troubleshooting.md` | [operations/troubleshooting.md](operations/troubleshooting.md) |
| `docs/operations/observability.md` | [operations/observability.md](operations/observability.md) |
| `docs/api/signals.md` | [write-data/README.md](write-data/README.md) |
| `docs/api/windows.md` | [query-data/README.md](query-data/README.md) |
| `docs/api/annotations.md` | [research/annotations.md](research/annotations.md) |
| `docs/api/datasets.md` | [research/datasets.md](research/datasets.md) |
| `docs/api/duplicates.md` | [research/duplicates.md](research/duplicates.md) |
| `docs/api/quality.md` | [research/quality.md](research/quality.md) |
| `docs/api/people.md` | [research/people.md](research/people.md) |
