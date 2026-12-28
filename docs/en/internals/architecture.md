# Request lifecycle

[Documentation](../../../README.en.md#documentation) · [Internals](README.md) · [简体中文](../../zh-CN/internals/architecture.md)

Trace the public entry points and their responsibilities below.

```mermaid
flowchart LR
  H[HTTPS request] --> A[Account and database grant]
  T[TLS TCP session] --> A
  A --> L[Database lease]
  L --> S[Application services]
  S --> D[Storage]
  D --> R[Samples and spans]
  R --> E[Response encoding]
```

## Instances and leases

| Transport | Lease lifetime | Source |
| --- | --- | --- |
| HTTPS | AcquireHTTP binds one request. Process endpoints are independent. | [Routes](../../../internal/transport/httpapi/routes.go) |
| TLS TCP | Hold a lease for the session. Repeat the database ID. Listing alone uses no lease. | [Dispatch](../../../internal/transport/tcpapi) |
| Offline CLI | Stop the service before opening the directory. Release on completion. | [Commands](../../../cmd/eegdb/command_database.go) |

## Trace an operation

HTTP leases last one request. A TCP lease lasts one authorized session. Both use shared application services and pass trusted actors to Storage. Refer to the [engine architecture](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/en/internals/architecture.md) for directory layout and persistence.

[Testing](testing.md)
