# Serialization and end-to-end latency

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/benchmarks/README.md)

Run from the repository root. These benchmarks encode requests without a TLS connection or database writes.

```bash
go test ./internal/transport/httpapi -run '^$' -bench '^Benchmark(JSON|Protobuf)WriteSample$' -benchmem -count 5
```

Record Go version, CPU, ns/op and allocations. For end-to-end measurements fix database, channels, width, concurrency and calibration mode. Separate initial handshake, reused sessions and server execution.

Correlate [request IDs](../operations/observability.md) with logs. Report failures and throttles alongside median and P95 latency for successful requests.

## Serialization cost of a single-sample request

The [HTTP microbenchmark](../../../internal/transport/httpapi/protobuf_bench_test.go) encodes a request in memory. Results cover those two encoding implementations. They exclude TLS, transport, authorization and storage.

| Request | Median ns/op | Go heap B/op | Allocations/op |
| --- | ---: | ---: | ---: |
| JSON | 350.80 | 256 | 7 |
| Protobuf | 60.83 | 8 | 1 |

Measured on Linux amd64, AMD Ryzen 5 9600X, Go 1.25.0 at revision `23d986b`. Times are medians of five runs. Measure client latency separately.
