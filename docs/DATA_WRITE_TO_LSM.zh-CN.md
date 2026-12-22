# 信号写入与 LSM 持久化 / Signal writes and LSM persistence

以一批从索引 1024 开始的 256 个采样点为例，它覆盖 `[1024,1280)`。每个通道有自己的采样网格。Study 描述通道类型、采样率和标定，写入时保留数字值与索引。

1. [HTTP 写入](../internal/transport/httpapi/handlers_channel_write.go) 从路径和查询参数选库、Study 和通道。TCP 在 `WriteBatchRequest` 中提供类型、起点、数量和字节。检查数量、字节宽度、数值范围与索引溢出。
2. Storage 的 `WriteContinuousBatch` 检查上下文、批次和通道定义，令缓存的传输令牌失效。MemTable 管理器将写入记入 WAL 并更新内存结构。写入响应确认接收数量，EDB 段按刷盘策略产生。
3. 容量、周期、显式 flush 或正常关闭触发刷盘。Storage 对通道分块，Codec 压缩载荷，SSTable 写入 `.edb`。`onMemTableFlushed` 读取段头，`PublishSSTable` 登记 L0 引用、索引范围、块数和写入序列。
4. 查询合并内存与已发布段，保留缺口。压实按层合并段并更新引用。启动恢复从元数据中的写入序列建立检查点，再恢复通道和 WAL。
5. 传输中断时比对覆盖范围和令牌再决定重试。事件追加独立确认。连续通道写入、事件写入和平台发布各有各的提交边界。

## 配置示例的含义

`memtable_size` 为 64 MiB，`memtable_count` 为 2，`flush_interval` 为 5 分钟。`max_block_duration_ms` 为 60000，和 1 秒的 `segment_duration_sec` 分属块与编码分段两个层次。示例的热写入、L1 和 L2 分别配置 `lz4`、`zstd`、`smallest`。目标合并文件为 256 MiB。可选冷存储使用本地目录。

[配置 / Configuration](../config.example.yaml) · [Storage](https://github.com/EEG-DB/eegdb-storage) · [Codec](https://github.com/EEG-DB/eegdb-codec)

## English

A 256-sample batch starting at 1024 occupies [1024, 1280) on its channel grid. HTTP selects the channel in the request, while TCP includes a typed little-endian batch. Validate count, byte width, numeric bounds and index overflow. Storage verifies the target, invalidates cached transfer tokens and writes through WAL and MemTable.

An acknowledgement reports accepted samples. Size, interval, explicit flush or clean shutdown triggers block encoding into EDB. The flush callback reads the file header and publishes an L0 reference with coverage, block count and write sequence. Reads merge memory and published segments with gap positions intact. Compaction replaces references. Recovery restores checkpoints and replays WAL for known studies. Verify coverage and tokens before retrying. Sample batches, appended events and platform publication have distinct commit boundaries.

The example uses two 64 MiB MemTables, a five-minute flush interval, a 60-second block cap and one-second coding segments. It configures LZ4, Zstd and Smallest for flush, L1 and L2, respectively, with 256 MiB target files and optional local cold storage.
