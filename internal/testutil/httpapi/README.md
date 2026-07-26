# HTTP API test helpers

This package contains reusable test infrastructure rather than test cases.

- `HTTPHarness` creates an isolated database, audit logger, and HTTP handler.
- Request helpers exercise the public HTTP middleware stack.
- All resources are registered with `testing.TB.Cleanup`.

The package is internal because no production consumer should depend on test
infrastructure.
