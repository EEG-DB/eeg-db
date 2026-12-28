# 区分序列化和端到端延迟

[文档目录](../../../README.md#文档目录) · [English](../../en/benchmarks/README.md)

从仓库根目录运行。此项只比较请求编码，不建立 TLS 连接或写库。

```bash
go test ./internal/transport/httpapi -run '^$' -bench '^Benchmark(JSON|Protobuf)WriteSample$' -benchmem -count 5
```

记录 Go 版本、CPU、ns/op 和分配次数。测量完整链路时，在相同测试库中固定通道数、窗口宽度、并发以及是否使用物理量。分开记录首次握手、复用会话和服务端处理时间。

用[请求 ID](../operations/observability.md)关联日志。报告中注明失败与限流次数，再比较成功请求的中位数与 P95。

## 单点写入请求的序列化开销

使用 [HTTP 微基准](../../../internal/transport/httpapi/protobuf_bench_test.go)在内存中编码请求。下表仅反映这两个编码实现的开销，不含 TLS、传输、鉴权和数据库写入。

| 请求 | 中位耗时 ns/op | Go 堆分配 B/op | 分配次数/op |
| --- | ---: | ---: | ---: |
| JSON | 350.80 | 256 | 7 |
| Protobuf | 60.83 | 8 | 1 |

测试环境为 Linux amd64、AMD Ryzen 5 9600X、Go 1.25.0，源码 `23d986b`。五次运行取中位数。完整链路需另测客户端延迟。
