# 文档维护

[文档目录](../../README.md#文档目录) · [English](../en/contributing.md)

每章在根目录中英文 README 中登记，在章内目录链接到具体任务。两种语言使用相同的相对路径和代码块。提交前从仓库根目录运行 `python3 scripts/check_docs.py --examples`。

运行前先审查示例。检查器会在临时目录启动 TCP 和 HTTPS 服务并运行 Go、Python 和 curl 示例，需要 Go、CGO、Bash、curl 和 Python 3。它还会比对 Swagger 路由与 TCP 消息字段。

先安装 `examples/tcp/python/requirements.txt` 中的依赖。

| 旧路径 | 新位置 |
| --- | --- |
| `docs/README.md` | [README.md](../../README.md) |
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
