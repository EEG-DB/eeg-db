# Go client

[Documentation](../../../README.en.md#documentation) · [Connect a client](README.md) · [简体中文](../../zh-CN/clients/go.md)

Run from the `eeg-db` root with your own user name. The example prompts for a password before connecting.

```bash
go run ./examples/tcp/go -user demo -database default
```

The [source](../../../examples/tcp/go/main.go) uses generated Go messages and the repository’s internal framing package. External projects can generate bindings and implement [framing](../tcp-protocol/framing.md) without importing restricted Go internal packages.

Use `-addr host:8081 -ca /path/to/ca.crt` for a remote endpoint. Check the new Study ID and `verified: [12, 0, -8, 9]`.
