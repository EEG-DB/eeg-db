# HTTP test harness

[简体中文](README.md)

The harness owns a temporary database and registers cleanup with the test. Select the plain, authenticated or access-logger constructor. Inspect the recorder returned by `Request`, create fixtures with `PostStudy` and wait for check jobs with `WaitForAdminJob`. The default database path helper is local to tests. Send full database paths in client code.

[HTTP routes](../../../docs/en/reference/http-api.md) · [Integration tests](../../../tests/README.en.md)
