# Test layout

[简体中文](README.md)

Run `make test` from the repository root. Unit tests live next to their packages. Integration suites cover HTTP routing, grants and data operations, plus TCP sessions and message round trips. Use `make test-integration` to isolate them and `t.TempDir()` for test databases.

[Guide](../docs/en/internals/testing.md) · [Harness](../internal/testutil/httpapi/README.en.md) · [Fixtures](testdata/README.en.md)
