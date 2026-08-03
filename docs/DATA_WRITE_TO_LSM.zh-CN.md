# EEGDB 数据写入与 LSM 落盘流程

本文以当前代码实现为准，说明 EEGDB 的脑电信号如何从写入接口进入 WAL、MemTable 和分层 SSTable，压缩在何处发生，以及 L0、L1、L2 和冷存储分别保存什么。它描述的是 EEGDB 的现状，而不是通用 LSM Tree 教程或 `DESIGN.md` 中尚未落地的设想。

## 1. 先理解 EEGDB 的数据结构特点

EEGDB 的信号存储不是任意 `key -> value` 的键值 LSM，而是针对 EEG 数据做了以下约束和优化：

- **Study 是隔离单元**：WAL、MemTable、SSTable 引用和 compaction 都按 `study_id` 管理。
- **Channel 是列**：一个 Study 有固定的 `ChannelDef` 列表；每个通道记录类型、采样率、量纲、数字/物理范围和换算参数。
- **SampleIndex 是排序坐标**：信号按通道内从 0 开始的 `SampleIndex` 排序，而不是为每个样本重复保存时间戳。时间可由 Study 起始时间、采样率和样本序号推导。
- **连续批次是主要形态**：`ColumnChunk` 表示一个通道从 `StartIndex` 开始的连续数组，支持 `int16`、24 位有效值的 `int32`、`float32`、`float64` 和 `int64`。
- **时间块内按通道列式存放**：一个 SSTable Block 覆盖一个样本区间，内部包含多个通道 Chunk；这既支持只读某个通道，也允许对时间对齐的多通道联合压缩。
- **不同采样率可共存**：每个 Chunk 保存相对 Block 起点的 `SampleStartOffset` 和自己的样本数，Block 大小上限按各通道采样率换算。
- **元数据与信号分离**：Study、Channel、Event、SSTable 引用、tombstone 等保存在 SQLite；密集信号保存在 `.edb` SSTable。当前事件写入走 SQLite，不经过信号 LSM。

因此，EEGDB 中可以把信号的逻辑键理解为：

```text
(study_id, channel_id, sample_index) -> typed sample value
```

其中 `study_id` 决定独立的写入和合并范围，`channel_id + sample_index` 决定 SSTable 内的列和顺序。

## 2. 总体流程

```mermaid
flowchart TD
    A[实时/API/TCP 连续样本] --> V[校验 Study、Channel 和 DataType]
    V --> R{启用 int16 Ring Buffer?}
    R -- 是 --> RB[按固定窗口对齐多通道]
    R -- 否 --> W[先追加 WAL]
    RB --> W
    W --> M[写入 Study MemTable]
    M --> Q{容量、定时、显式 Flush 或关闭?}
    Q -- 否 --> M
    Q -- 是 --> B[按采样率和连续索引切分时间块]
    B --> C[逐 Chunk 信号编码和可选跨通道 Bundle]
    C --> S0[生成 L0 .edb 并 fsync]
    S0 --> P[SQLite 原子发布 SSTableRef]
    P --> CL[清空 MemTable]
    CL --> CP[WAL Sync + Checkpoint，删除旧 WAL]
    P --> K{同层活动文件不少于 2 个?}
    K -- L0 --> S1[读取、合并、重编码为 L1]
    K -- L1 --> S2[读取、合并、重编码为 L2]
    S1 --> T[原子发布新文件并 tombstone 旧文件]
    S2 --> T
    S2 --> O{启用且达到 offload level?}
    O -- 是 --> CS[复制到 local/S3 冷存储并记录 RemoteKey]
    T --> GC[宽限期后 GC 物理删除旧文件]

    E[EDF/BDF 文件导入] --> EB[按 EDF Data Record 聚合时间块]
    EB --> C
```

EDF/BDF 导入从“按时间块编码”处接入：它直接生成 L0 SSTable，不写实时 WAL，也不进入 MemTable。

## 3. 实时写入：从接口到 WAL 和 MemTable

### 3.1 写入入口与校验

主要入口位于 `pkg/db/signal_write.go`：

- `WriteSample`：写一个 `int16` 样本；
- `WriteSampleBatch`：写带显式索引的 `int16` 批次；
- `WriteContinuousBatch`：写连续的 typed batch。

写入前会读取 Study 的通道定义，检查通道是否存在，并保证写入 `DataType` 与 `ChannelDef.DataType` 一致。连续 typed batch 还会校验切片类型和长度。

### 3.2 可选 Ring Buffer

`ring_buffer_window_ms > 0` 时，`int16` 连续数据先进入按 Study 管理的 ring buffer：

- 窗口样本数由时间窗口和 512 Hz 基准换算；
- 如果已登记 Study 通道，只有所有预期通道都覆盖完整窗口时才向下游释放；
- 释放顺序按 `channel_id` 排序，所有通道使用相同窗口起点；
- 显式 Flush 时会排空未满窗口。

它的作用是把多通道实时到达的数据整理为对齐窗口，从而提高后续跨通道 bundle 压缩的机会。Ring Buffer 自身不持久化；数据只有被释放到下游后才写 WAL。因此启用后，尚未形成完整窗口的数据仍只在内存中。

### 3.3 WAL：先记录，再修改 MemTable

下游按以下顺序执行：

1. 将每个样本追加到该 Study 的 WAL；
2. WAL 成功后再写 MemTable；
3. MemTable 达到容量阈值时触发 best-effort 自动 Flush。

WAL 目录和文件形态为：

```text
<data_dir>/wal/<study_id>/
├── 000001.wal
└── checkpoint
```

每条 WAL 记录包含单调 `Sequence`、`StudyID`、`ChannelID`、`SampleIndex`、`DataType`、原始值和 CRC32。`int16` 使用紧凑记录；其他类型统一用 64 位 `RawValue` 保存其位表示。WAL 写入当前经过 `bufio.Writer`，普通写接口不会逐条 `fsync`；`Sync`、Checkpoint 或关闭文件时才 flush 并同步到磁盘，因此它能保证 WAL 先于 MemTable 修改，但单次接口返回不等价于已完成掉电级持久化。

数据库启动时读取所有 Study 的 WAL，只回放 `Sequence > checkpoint` 的合法记录；CRC 错误记录会被跳过。回放数据重新进入 MemTable，达到容量阈值时可以再次 Flush。

### 3.4 MemTable：按 Study、通道和类型组织

每个 Study 最多对应一个当前 MemTable，内部有两类容器：

```text
MemTable
├── records[channel_id] -> []MemTableRecord
│   └── int16 的显式/稀疏 SampleIndex 写入
├── typed[channel_id] -> TypedChannelBuffer
│   └── 连续 int16/int24/float32/float64/int64 数组
├── nextIndex[channel_id]
└── minIndex / maxIndex / approximate size
```

`records` 在 Flush 前按 `SampleIndex` 排序；typed buffer 要求同一通道后续批次从上批结尾连续追加。MemTable 同时服务热数据查询和落盘前聚合。

当前实现没有传统 LSM 中“可写 MemTable 原子切换为独立 Immutable MemTable”的阶段。Flush 会持有当前 MemTable 的写锁完成 SSTable 构建，成功发布后再清空它。

## 4. Flush：MemTable 如何生成 L0 SSTable

Flush 可由以下条件触发：

- MemTable 估算容量达到 `memtable_size`；
- 后台 `flush_interval` 到期；
- 显式调用 `FlushMemTable`；
- 数据库正常关闭或备份前主动 Flush。

处理次序刻意保证可恢复性：

1. 若启用了 Ring Buffer，先将其待处理数据排入 WAL 和 MemTable；
2. 获取 Study 的 Channel Manifest；
3. 按通道采样率把连续数据切成不超过配置时长的 Span，索引缺口会产生新 Span；
4. 相同 `blockStart` 的不同通道组成一个 Block，Chunk 按 `channel_id` 排序；
5. Writer 对 Chunk 编码，写完 Header、数据块、索引、Bloom 和 Footer，并 `fsync` 文件；
6. 构造 `SSTableRef{Level: 0}`，在 SQLite 事务中发布文件引用并推进 Study 高水位；
7. 只有发布成功后才清空 MemTable；
8. 最后同步 WAL、写 checkpoint 并删除已覆盖的 `.wal` 文件。

如果第 6 步发布失败，新 `.edb` 会被删除，MemTable 和 WAL 保留。若在发布前崩溃，WAL 可回放；若在发布后、Checkpoint 前崩溃，查询侧和 compaction 的高水位逻辑负责处理可能的重叠数据。

## 5. SSTable 的物理存储特点

L0、L1 和 L2 使用相同的 `.edb` v2 文件格式，Level 保存在 SQLite 的 `SSTableRef` 中，不写入另一套文件布局。

```text
EEG-SSTable (.edb)
├── File Header，64 B
│   ├── magic/version/flags/header CRC32
│   ├── 全文件 MinIndex/MaxIndex
│   ├── Channel 数、Block 数、BlockDurationMs
│   └── Channel Directory/Data Blocks 偏移
├── Channel Directory，256 B × channel count
│   └── 标签、类型、单位、采样率、数字/物理范围、scale/offset 等
├── Data Blocks，按 BlockStartIndex 升序
│   ├── Block Header，32 B
│   ├── 动态 Channel Bitmap
│   ├── Chunk Header，24 B × chunk count
│   ├── 各 Chunk 压缩数据或 Bundle 引用
│   ├── 可选多通道 Bundle Payload
│   └── Block CRC32 + padding，8 B
├── Block Index，32 B × block count
│   └── [MinIndex, MaxIndex)、文件偏移和大小
├── Channel Index，48 B × channel count
│   └── 首 Block、Block 数、样本数、索引范围等
├── 每通道 Bloom Filter（可选）
└── File Footer，32 B
    └── Block/Channel/Event/Bloom 索引偏移
```

Chunk Header 保存 `DataType`、最终 `CompressAlgo`、样本数、压缩前后大小、相对 Block 起点的样本偏移和 CRC16。Block 另有 CRC32，File Header 也有 CRC32，形成 Chunk、Block、File Header 三层完整性检查。

读取时先用 SQLite 的 `SSTableRef.IndexRange` 排除无关文件，再用文件内 Channel/Block Index 和 Bloom Filter 缩小到相关块。小于 64 MiB 的文件整体读入内存，大文件使用只读 mmap；支持范围解码的 codec 只解目标样本段。

## 6. 压缩流程

压缩发生在 SSTable Writer 写 Chunk 时，而不是写 WAL 或 MemTable 时。整体顺序是：

```text
typed samples
  -> 单通道信号编码
  -> 可选 LZ4/Zstd 二级包装或格式编码候选
  -> 可选多通道 Bundle 候选
  -> 只在结果更小时采用候选
  -> 将最终 algo + payload 写入 Chunk
```

### 6.1 按数据类型的编码

| 数据类型 | 单通道编码 | 可选二级/候选策略 |
| --- | --- | --- |
| ADC `int16` | 分段 Delta+BitPack | LZ4、Zstd；`best` 还比较 Predictive Rice、FLAC、WavPack |
| ADC RAW `int24` | 在 `int32` 宿主中编码，落盘未压缩大小按 3 B/样本计算；分段 Delta+BitPack | 与 `int16` 相同，并额外比较 FrameBitPack |
| `float32` | Gorilla XOR | LZ4 或 Zstd；可选固定 µV 步长量化 |
| `float64` | Gorilla XOR | LZ4 或 Zstd |
| `int64` | Delta-of-Delta + Simple8b | LZ4 或 Zstd |
| Event Chunk | 字典/RLE | LZ4 或 Zstd；但当前业务事件实际写入 SQLite |

`BlockCodecBest` 不是固定算法名，而是尝试多个候选并选择 payload 最短者。LZ4/Zstd 包装只有在“压缩结果 + 4 字节内层长度”仍比原信号 payload 更小时才会保留，否则继续使用内层编码。

### 6.2 跨通道 Bundle

同一个 Block 中至少两个 Chunk 同时满足以下条件时，可尝试 bundle：

- 都是 `int16` 或 `int24`，且类型相同；
- 样本数、`StartIndex` 和采样率相同；
- 未启用有损编码；
- Block codec 为 `best` 或 `flac`。

Writer 会比较独立 Chunk 总大小与候选 bundle 总大小：

- Multi-Channel FLAC；
- Multi-Channel Predictive Rice（`best`）；
- Graph Rice，即自适应选择父通道后编码残差（`best`）。

只有 bundle 加上每通道引用描述仍然更小时才采用。每个 Chunk 保留自己的 Channel Header，但数据区改为指向共享 Bundle Payload，因此仍能按单通道范围读取。

### 6.3 可选有损压缩

`import_lossy_codec` 可配置：

- `dwt`：Haar DWT、阈值和量化，适用于 `int16/int24`；
- `dct`：DCT-II 后保留部分系数，适用于 `int16/int24`；
- `uv1`、`uv0.1`、`uv0.01`、`uv0.001`：按指定 µV 步长量化 `float32`。

启用有损模式会关闭跨通道 bundle。默认是 `none`，即全链路无损。

## 7. LSM 各层如何存储

| 层级 | 产生方式 | 物理位置与格式 | 文件组织 | 压缩策略 | 生命周期 |
| --- | --- | --- | --- | --- | --- |
| WAL | 实时写入先行追加 | `<data_dir>/wal/<study_id>/*.wal` | 每样本一条带 Sequence 和 CRC 的记录 | 不压缩 | SSTable 发布、MemTable 清空后 Checkpoint 并清理 |
| MemTable | WAL 成功后写入 | 进程内存，按 Study 独立 | `channel_id -> records/typed buffer` | 不压缩 | 达容量、定时、显式或关闭时 Flush |
| L0 | MemTable Flush；EDF/BDF 直接导入 | `<data_dir>/sstables/*.edb` | 可有多个时间范围相邻或重叠的不可变文件 | Flush/导入配置的 codec；可 bundle/有损 | 同一 Study 至少 2 个活动 L0 时可合并到 L1 |
| L1 | 合并至少 2 个活动 L0 | `<data_dir>/sstables/<study>_L1_*.edb` | 读取源文件，按通道合并、重新分块并写成单文件 | `compact_block_codec`，默认 Zstd；compaction 不延续有损模式，但源数据若已是有损则无法恢复精度 | 至少 2 个活动 L1 时可合并到 L2 |
| L2 | 合并至少 2 个活动 L1 | `<data_dir>/sstables/<study>_L2_*.edb` | 当前最高稳定层，格式与其他层相同 | 同 L1，重新编码 | 当前没有 L2→L3 compaction；可进入冷存储 |
| 冷副本 | 新 compaction 输出达到 offload level | local 目录或 S3 兼容对象，key 为 `<study_id>/<filename>` | 保存完整 `.edb` 对象，SQLite 记录 `RemoteKey` | 不再次压缩 | 本地缺失时下载到 SSTable/cache 路径后读取 |

### 7.1 L0

L0 是所有新 SSTable 的入口层：实时 Flush 明确写 `Level=0`；EDF/BDF 初次导入的引用默认也是 0。多个 L0 允许索引范围重叠，查询时按起始索引排序并用高水位去重。

### 7.2 L1

当一个 Study 有至少两个未 tombstone 的本地 L0 文件时，compaction 会：

1. 按 `CreatedAt`、`IndexRange.Start` 排序源文件；
2. 对每个通道读取 `[minIndex, maxIndex)`；
3. 用高水位跳过重叠部分；
4. 根据通道采样率重新切块；
5. 用 compaction codec 写一个新的 L1 文件。

当前 compaction 的通道合并分支覆盖 `int16`、`int24`、`float32` 和 `float64`，尚未覆盖 `int64`。因此包含 `int64` 信号的 Study 不应依赖现有 compaction 保留该类型的数据；这是当前实现边界，不是 SSTable 格式限制。

新文件完整落盘后，在一个 SQLite 事务中发布 L1、把所有输入引用标记为 tombstone，并加入 `pending_gc`。随后尽力在旧 `.edb` File Header 上写 tombstone 标记；达到 GC 宽限期后才物理删除。

### 7.3 L2 和冷存储

同一次 `CompactStudy` 会先尝试 L0→L1，再尝试 L1→L2。当至少有两个活动 L1 时生成一个 L2。当前实现到 L2 为止，没有更高层的按大小或文件数分级策略。

启用冷存储且新文件 Level 达到 `offload_level`（默认 2）时，compaction 在提交元数据前先把 `.edb` 上传/复制到 local 或 S3 后端并写入 `RemoteKey`。当前实现不会在上传成功后立即删除本地热副本；“远端拉回”仅在本地文件已经不存在时发生。

## 8. EDF/BDF 批量导入的旁路流程

EDF/BDF 是已经排好序的大文件，不需要实时写路径的随机写缓冲，因此直接构建 SSTable：

1. 解析 EDF/BDF Header，将每个 Signal 映射为 `ChannelDef`；
2. EDF 数字值保存为 `int16`，BDF 24 位数字值以 `int32` 承载并按 int24 编码；
3. 顺序读取 Data Record，按 `import_max_block_duration_ms` 聚合；
4. 每个时间块为所有通道生成对齐 ColumnChunk；
5. 直接压缩并写 L0 `.edb`；
6. 完成后将 Study、Channel、Event 和 SSTableRef 原子写入 SQLite。

默认导入块上限是 10 秒，实时块设计默认值是 1 秒。导入可保存部分 SSTable 和 resume job，恢复时从记录边界继续写新的 L0 文件。

## 9. 崩溃一致性与删除语义

关键顺序是：

```text
WAL append
  -> MemTable mutation
  -> complete and fsync new SSTable
  -> publish SSTableRef in SQLite transaction
  -> clear MemTable
  -> WAL checkpoint
```

这使以下恢复路径成立：

- SSTable 未完成：SQLite 不可见，WAL 回放；
- SSTable 完成但未发布：WAL 仍可回放，孤儿文件可由检查工具发现；
- SSTable 已发布但 WAL 未 checkpoint：可能回放出重叠热数据，读取/compaction 使用索引高水位去重；
- compaction 新文件未提交：旧文件仍是活动引用；
- compaction 已提交：新文件可见，旧引用 tombstone 并延迟 GC。

SSTable 是不可变文件。更新不是原地修改样本，而是生成新文件并通过 SQLite 事务切换引用；唯一的原地 Header 修改是为废弃文件设置 tombstone 标志并重算 Header CRC。

## 10. 当前实现中的配置注意点

配置层定义了三类 codec：

```yaml
storage:
  flush_block_codec: lz4
  import_block_codec: best
  compact_block_codec: zstd
```

但当前 `db.Open` 构造 MemTableManager 时实际传入的是 `ImportBlockDurationMs`、`ImportBlockCodec` 和 `ImportLossyCodec`，而不是 `BlockDurationMs`、`FlushBlockCodec`。因此现版本的实时 MemTable Flush 实际与 EDF 导入共享 import 块时长、codec 和有损设置；`flush_block_codec` 与 `max_block_duration_ms` 虽已进入 Options，目前没有接到该构造路径。排查压缩结果或调参时应以这条实际调用链为准。

另外，WAL 中虽然定义了 64 MiB 上限常量，当前写路径尚未据此执行 segment rotation；文档中的 WAL 文件编号不能理解为已经实现按大小自动轮转。

## 11. 代码索引

| 主题 | 实现位置 |
| --- | --- |
| 实时写入口 | `pkg/db/signal_write.go` |
| Ring Buffer | `pkg/engine/ringbuf/manager.go`、`pkg/db/db_ringbuf.go` |
| WAL 和恢复 | `pkg/engine/wal.go`、`pkg/db/recovery.go` |
| MemTable 和 Flush | `pkg/engine/memtable.go`、`pkg/db/flush.go` |
| SSTable 布局与写入 | `pkg/sstable/layout.go`、`pkg/sstable/writer.go` |
| Chunk 与 Bundle 压缩 | `pkg/sstable/chunk_codec.go`、`pkg/sstable/bundle.go` |
| 分层合并 | `pkg/engine/compaction/compact.go`、`pkg/db/compaction.go` |
| 元数据原子发布 | `pkg/meta/storage.go`、`pkg/meta/migrate.go` |
| EDF/BDF 直接导入 | `pkg/ingest/edf.go`、`pkg/ingest/import_resume.go` |
| 冷存储 | `pkg/db/db_cold.go`、`pkg/coldstorage/` |
