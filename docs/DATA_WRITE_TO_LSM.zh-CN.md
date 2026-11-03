# EEGDB 数据写入与 LSM 落盘流程

本文以当前代码实现为准，说明 EEGDB 的脑电信号如何从写入接口进入 WAL、MemTable 和分层 SSTable，压缩在何处发生，以及 L0、L1、L2 和冷存储分别保存什么。它描述的是 EEGDB 的现状，而不是通用 LSM Tree 教程或 `DESIGN.md` 中尚未落地的设想。

## 1. 先理解 EEGDB 的数据结构特点

EEGDB 的信号存储不是任意 `key -> value` 的键值 LSM，而是针对 EEG 数据做了以下约束和优化：

- **Study 是隔离单元**：WAL、MemTable、SSTable 引用和 compaction 都按 `study_id` 管理。
- **Channel 是列**：一个 Study 有固定的 `ChannelDef` 列表；每个通道记录类型、采样率、量纲、数字/物理范围和换算参数。
- **SampleIndex 是排序坐标**：信号按通道内从 0 开始的 `SampleIndex` 排序，而不是为每个样本重复保存时间戳。时间可由 Study 起始时间、采样率和样本序号推导。
- **连续批次是主要形态**：`ColumnChunk` 表示一个通道从 `StartIndex` 开始的连续数组，支持 `int16`、24 位有效值的 `int32`、`float32`、`float64` 和 `int64`。
- **时间块内按通道列式存放**：一个 SSTable Block 覆盖一个样本区间，内部包含多个通道 Chunk；这既支持只读某个通道，也允许对时间对齐的多通道联合压缩。
- **不同采样率可共存**：每个 Chunk 保存相对 Block 起点的 `SampleStartOffsetInWindow` 和自己的样本数，Block 大小上限按各通道采样率换算。
- **元数据与信号分离**：Study、Channel、Event、SSTable 引用、tombstone 等保存在 SQLite；密集信号保存在 `.edb` SSTable。当前事件写入走 SQLite，不经过信号 LSM。

因此，EEGDB 中可以把信号的逻辑键理解为：

```text
(study_id, channel_id, sample_index) -> typed sample value
```

其中 `study_id` 决定独立的写入和合并范围，`channel_id + sample_index` 决定 SSTable 内的列和顺序。

### 1.1 Study：顶层逻辑聚合与隔离边界

`Study` 表示一次 EEG 记录实体，也是写入、查询、恢复、压缩合并和删除的隔离边界。它包含以下几组内容：

- **身份与目录信息**：`StudyID`、名称、创建时间、`SubjectID`、`PatientID`；
- **信号范围摘要**：`StartIndex`、`EndIndex`、`NumSamples`；
- **可检索属性**：实验室、负责人、设备、范式、群体、条件、Session、伦理审批及自定义键值；
- **通道清单**：固定的 `[]ChannelDef`，描述 Study 内每一列信号；
- **事件与试次语义**：事件独立保存，通过 `study_id` 归属 Study，查询时可进一步按 `trial_id` 聚合为 Trial；
- **采集与导入信息**：记录起始时间、EDF Data Record 时长、源格式与格式告警；
- **源文件溯源**：原文件名、URI、SHA-256、大小、修改/导入时间、导入者和软件版本；
- **物理信号引用**：活动或 tombstone 状态的 `SSTableRef`。物理路径属于内部存储信息，不进入公共 Study 元数据投影。

逻辑上可以把它看成下面的聚合：

```text
Study (study_id)
├── Base Metadata：身份、时间、样本范围、采集格式
├── Attributes：标准属性 + Custom 键值
├── Channels[]：固定信号列定义
├── Events[] ──按 trial_id──> Trial 视图
├── SourceFile：导入来源与校验信息
├── QualityAnnotations / QualitySummaries
└── Signal Storage
    ├── WAL + MemTable：尚未稳定落盘的热数据
    └── SSTableRefs[] ──> L0/L1/L2 .edb 文件或冷存储对象
```

物理上 Study 没有被序列化为一个大对象。SQLite 将它拆为 `studies`、`study_attrs`、`study_channels`、`study_events`、`study_source_files`、`study_sstable_files`、`quality_annotations` 和 `quality_summaries` 等表，密集样本则位于 `.edb` 文件。各部分以 `study_id` 关联。这样目录查询无需读取信号文件，通道读取也无需加载事件和所有属性。

读取侧为不同用途提供较小投影：公共 `StudyMetadata` 不暴露服务器本地路径、事件行和 SSTable 引用；`SignalManifest` 只包含样本边界、通道定义和 SSTable 引用；恢复流程只加载 `StudyID + Channels`。通道 schema 创建后不可通过元数据更新接口修改，避免已有样本与解释规则失配。

### 1.2 StudyAttrs：可检索实验属性

`StudyAttrs` 的标准字段包括 `Lab`、`PrincipalInvestigator`、`DeviceType`、`DeviceSerial`、`SamplingRate`、`Paradigm`、`Population`、`Condition`、`Session` 和 `EthicsApproval`，并允许 `Custom map[string]string` 扩展。保存时标准字段与自定义字段都展平为 `attr_key -> attr_value` 行，并对键值建立索引，因此可以在不修改表结构的情况下增加项目特有属性。这里的 `Session` 当前是 Study 的检索属性，不是拥有独立生命周期的子实体。

### 1.3 ChannelDef：Study 内固定的信号列定义

每个 `ChannelDef` 由 `ChannelID` 唯一定位，包含标签、通道类型、单位、数据类型、采样率、每 Record 样本数、物理/数字范围、`ScaleFactor`、`Offset`、传感器和预滤波信息。它同时承担三项职责：写入时校验通道和样本类型；SSTable Writer 构造 256 B Channel Directory；读取或导出时将数字值解释为正确单位和物理量。不同通道可有不同采样率，但同一通道的样本以自己的 `SampleIndex` 连续递增。

### 1.4 Event 与 Trial：时间语义层

`Event` 包含事件 ID、类型、微秒级 onset/duration、通道范围、code、描述、`trial_id`、来源、置信度和自定义属性。事件类型为 stimulus、response、artifact 或 marker；`ChannelID=0xFFFF` 表示全局事件。事件写入 SQLite 的 `study_events`，不进入信号 WAL、MemTable 或 `.edb` Chunk。

`Trial` 不是独立持久化表，而是把同一 `trial_id` 的事件按时间聚合得到的查询视图。它组织 stimulus、response、marker、artifact 和完整事件序列，并可计算反应时间、正确性、条件及试次属性。

### 1.5 ColumnChunk、Block 与多采样率组织

`ColumnChunk` 是写入 SSTable 前的单通道连续数组，保存 `ChannelID`、`DataType`、`StartIndex`，以及与类型匹配的一个样本切片。Block 是文件中的时间范围容器：相同起点附近的多个通道 Chunk 按 `channel_id` 排列在同一 Block。Chunk 的 `SampleStartOffsetInWindow` 和样本数独立保存，因此不同采样率通道不必拥有相同的数组长度。索引缺口会切出新的连续 Span，而不会用虚构样本填充。

### 1.6 SSTableRef：逻辑 Study 到物理文件的桥梁

`SSTableRef` 记录文件路径、Shard、样本索引范围、Block 数、大小、LSM Level、冷存储 `RemoteKey`、创建时间和 tombstone 状态。查询先用这些引用筛选可能命中的文件，再读取 `.edb` 内部索引。Flush 或 compaction 都遵循“先完整写新文件，再用 SQLite 事务发布引用”的顺序；旧引用先标记 tombstone，宽限期后才物理删除。

### 1.7 WAL、MemTable 与 SSTable 的职责边界

这三种结构保存的是同一信号在不同生命周期阶段的表示：WAL 是按 Sequence 排列的恢复日志；MemTable 是按 Study、通道、类型组织的内存聚合；SSTable 是按 Block/Chunk 编排、带索引和压缩的不可变文件。WAL 和 MemTable 不保存完整 Study 元数据，只携带定位样本所需的 Study、Channel、Index、类型和值；通道解释规则从 SQLite 中的 Channel Manifest 取得。

### 1.8 质量结构：标注与汇总分离

`QualityAnnotation` 描述某 Study、可选通道及样本/时间范围内的质量问题，保存类型、严重度、置信度、来源、算法版本、指标和人工复核信息。`QualitySummary` 是按 Study/通道维护的聚合统计，用于快速显示标注数、坏样本数、最差严重度和最近扫描信息。质量数据与原始信号分离，既不会改写样本，也不会参与 LSM compaction；质量检测产生的 artifact 还可以用约定来源镜像为 Event。

## 2. 总体流程

```mermaid
flowchart TD
    A[实时/API/TCP 连续样本] --> V[校验 Study、Channel 和 DataType]
    V --> R{启用 int16 Ring Buffer?}
    R -- 是 --> RB[按固定窗口对齐多通道]
    R -- 否 --> W[先追加 WAL]
    RB --> W
    W --> M[写入 active MemTable]
    M --> Q{容量、定时、显式 Flush 或关闭?}
    Q -- 否 --> M
    Q -- 是 --> I[active 切换为 immutable，并创建新 active]
    I --> B[按采样率和连续索引切分时间块]
    B --> C[逐 Chunk 信号编码和可选跨通道 Bundle]
    C --> S0[生成 L0 .edb 并 fsync]
    S0 --> P[SQLite 原子发布 SSTableRef]
    P --> CL[移除已发布的 immutable]
    CL --> CP[WAL Checkpoint 到该代 Sequence，删除已覆盖 WAL]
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

主要入口位于 `eegdb-storage/internal/db/signal_write.go`：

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

每条 WAL 记录包含单调 `Sequence`、`StudyID`、`ChannelID`、`SampleIndex`、`DataType`、原始值和 CRC32。`int16` 使用紧凑记录；其他类型统一用 64 位 `RawValue` 保存其位表示。WAL 写入经过 `bufio.Writer`，单样本或一个批次追加完成后会 flush 并 `fsync`，成功响应因此位于掉电级持久化边界之后；随后才修改 MemTable。

数据库启动时读取所有 Study 的 WAL，只回放 `Sequence > checkpoint` 的合法记录；CRC 错误记录会被跳过。回放数据重新进入 MemTable，达到容量阈值时可以再次 Flush。

### 3.4 MemTable：按 Study、通道和类型组织

每个 Study 默认维护 2 个 MemTable：1 个 active MemTable 接收写入，最多 1 个 immutable MemTable 等待或正在刷盘。`memtable_count` 可以增加总数，但不得小于 2。单个 MemTable 内部有两类容器：

```text
MemTable
├── records[channel_id] -> []MemTableRecord
│   └── int16 的显式/稀疏 SampleIndex 写入
├── typed[channel_id] -> TypedBatchSkipList(start_index)
│   └── 按批次起点排序的 int16/int24/float32/float64/int64 数组
├── nextIndex[channel_id]
└── minIndex / maxIndex / approximate size
```

`records` 在 Flush 前按 `SampleIndex` 排序；连续 typed batch 按 `start_index` 插入跳表，可以乱序到达。相同起点的重传替换旧批次，不同起点发生重叠时以后到达的数据覆盖重叠样本。查询和 Flush 会按真实索引聚合为一个或多个连续 Span，索引缺口保持为独立 Span。MemTable 同时服务热数据查询和落盘前聚合。

active 达到 `memtable_size` 后会原子切换为 immutable，并立即创建新的 active，因此 SSTable 编码和发布不会阻塞下一代正常写入。immutable 槽位全部占满且新 active 也已满时，写入会等待最老的 immutable 完成，以限制内存占用。查询按“最老 immutable → 最新 immutable → active”的顺序合并尚未落盘的数据。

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
7. 发布成功后从 immutable 队列移除这一代 MemTable；
8. 最后把 WAL checkpoint 精确推进到该代 MemTable 的最大 Sequence，只删除完全被覆盖的 `.wal` 文件；新 active 对应的 WAL 仍保留。

如果第 6 步发布失败，新 `.edb` 会被删除，MemTable 和 WAL 保留。若在发布前崩溃，WAL 可回放；若在发布后、Checkpoint 前崩溃，查询侧和 compaction 的高水位逻辑负责处理可能的重叠数据。

## 5. SSTable 的物理存储特点

L0、L1 和 L2 使用相同的 `.edb` v1 文件格式，Level 保存在 SQLite 的 `SSTableRef` 中，不写入另一套文件布局。

```text
EEG-SSTable (.edb)
├── File Header，64 B
│   ├── magic/version/flags/header CRC32
│   ├── 全文件 MinSampleIndex/MaxSampleIndex
│   ├── Channel 数、Block 数、WindowDurationMs
│   └── Channel Directory/Data Blocks 偏移
├── Channel Directory，256 B × channel count
│   └── 标签、类型、单位、采样率、数字/物理范围、scale/offset 等
├── Data Blocks，按 WindowStartOffsetUS 升序
│   ├── Block Header，32 B
│   ├── 动态 Channel Bitmap
│   ├── Chunk Header，24 B × chunk count
│   ├── 各 Chunk 压缩数据或 Bundle 引用
│   │   └── codec 内部可再拆为 Segment/Partition/Frame
│   ├── 可选多通道 Bundle Payload
│   └── Block CRC32 + padding，8 B
├── Block Index，32 B × block count
│   └── [MinSampleIndex, MaxSampleIndex)、文件偏移和大小
├── Channel Index，48 B × channel count
│   └── 首 Block、Block 数、样本数、索引范围等
├── 每通道 Bloom Filter（可选）
└── File Footer，32 B
    └── Block/Channel/Event/Bloom 索引偏移
```

Chunk Header 保存 `DataType`、最终 `CompressAlgo`、样本数、压缩前后大小、`SampleStartOffsetInWindow` 和 CRC16。`WindowStartOffsetUS` 是相对于 Study 起始时刻 `T₀` 的微秒偏移；Chunk 的偏移则以该通道的样本数为单位。Block 另有 CRC32，File Header 也有 CRC32，形成 Chunk、Block、File Header 三层完整性检查。

读取时先用 SQLite 的 `SSTableRef.IndexRange` 排除无关文件，再用文件内 Channel/Block Index 和 Bloom Filter 缩小到相关块。小于 64 MiB 的文件整体读入内存，大文件使用只读 mmap；支持范围解码的 codec 只解目标样本段。

## 6. 压缩流程

压缩发生在 SSTable Writer 写 Chunk 时，而不是写 WAL 或 MemTable 时。整体顺序是：

```text
typed samples
  -> 按 codec Segment/Partition 切分
  -> 单通道信号编码
  -> 可选 LZ4/Zstd 二级包装或格式编码候选
  -> 可选多通道 Bundle 候选
  -> 只在结果更小时采用候选
  -> 将最终 algo + payload 写入 Chunk
```

### 6.1 按数据类型的编码

| 数据类型 | 单通道编码 | 可选二级/候选策略 |
| --- | --- | --- |
| ADC `int16` | 分段 Delta+BitPack | LZ4、Zstd；`best` 还比较 Predictive Rice、AdaptivePCM、FLAC、WavPack |
| ADC RAW `int24` | 在 `int32` 宿主中编码，落盘未压缩大小按 3 B/样本计算；分段 Delta+BitPack | 与 `int16` 相同，并额外比较 FrameBitPack |
| `float32` | 优先按通道 `ScaleFactor/Offset` 做逐位可逆仿射整数化；不成立时回退 Gorilla XOR | 整数化后复用 PCM Best；Gorilla 可用 LZ4 或 Zstd；可选误差约束 µV 量化 |
| `float64` | 优先按通道 `ScaleFactor/Offset` 做逐位可逆仿射整数化；不成立时回退 Gorilla XOR | 整数化后复用 PCM Best；Gorilla 可用 LZ4 或 Zstd；可选误差约束 µV 量化 |
| `int64` | Delta-of-Delta + Simple8b | LZ4 或 Zstd |
| Event Chunk | 字典/RLE | LZ4 或 Zstd；但当前业务事件实际写入 SQLite |

`BlockCodecFast`、`BlockCodecBalanced`、`BlockCodecSmallest` 是三档自适应模式：分别偏向编码速度、综合收益和最小 payload。LZ4/Zstd 包装只有在“压缩结果 + 4 字节内层长度”仍比原信号 payload 更小时才会保留，否则继续使用内层编码。

Best 选择器支持两种确定性策略：`smallest` 始终选择最短 payload，适合 L2 归档；`balanced` 只有在较慢候选同时节省至少 5% 和 256 bytes 时才升级，适合导入路径。稳定流会复用上次胜者，并根据胜者与次优候选的差距按 16/64/256/1024 块动态安排完整审计；画像漂移、块形状变化或安全基线失败会立即重新评估。候选探索使用有界 worker，避免并发导入时为每个块同时启动全部编码器。

### 6.2 Compression Segment：Chunk 内部为什么还要分段

#### 6.2.1 Block、Chunk、Segment 和 Partition 的关系

代码中有几个容易混淆的“分段”概念，它们处在不同层级：

```text
SSTable File
└── Block：归属于一个存储时间窗口的一组多通道数据
    └── ColumnChunk：Block 内某一个 Channel 的连续 typed samples
        └── Codec Segment：约固定时长的编码窗口
            └── Algorithm Partition/Frame：某些 codec 自己的独立解码单元
```

| 名称 | 决定参数 | 典型默认值 | 主要目的 |
| --- | --- | --- | --- |
| SSTable Block | `max_block_duration_ms` 或 `import_max_block_duration_ms`（兼容保留的 YAML 键名） | 代码默认实时 1 秒、导入 10 秒 | 文件索引、按存储时间窗口定位、多通道对齐 |
| ColumnChunk | Block、通道采样率、索引连续性 | 一个 Block 内每通道一个或多个 Chunk | 保存通道类型、起点、样本数和最终 codec |
| Codec Segment | `segment_duration_sec × sample_rate` | 1 秒对应的样本数 | 限制局部统计范围，避免一个异常跳变影响整个 Chunk，并支持范围解码 |
| Rice Partition | codec 内固定值 | 256 样本 | 独立选择 predictor 和 Rice 参数，独立解码 |
| FLAC Frame | 使用 Codec Segment 的样本数 | 约 1 秒，最少 16 样本 | FLAC 帧级预测和范围跳过 |

Block 决定“从文件中读哪一块”，Segment/Partition 决定“进入 Chunk 后解码哪一小段”。例如，512 Hz 通道写入一个 10 秒 Block 时，Chunk 有 5120 个样本；默认 `segment_duration_sec=1` 时，Delta+BitPack 会在这个 Chunk 内形成 10 个 512 样本 Segment。

#### 6.2.2 Segment 长度如何计算

统一计算位于 codec 的 `internal/codec/segment`：

```text
segmentSamples = round(sampleRate × segmentDurationSec)
```

规则如下：

- 默认 `segmentDurationSec = 1.0`；
- 已知采样率时四舍五入到整数样本，并保证至少 1 个样本；
- 采样率未知或小于等于 0 时使用 `FallbackSamples = 250`；
- EEGDB 打开数据库时调用 `SetSegmentDurationSec`；该值是进程全局配置，只初始化一次，同一进程随后打开的数据库必须使用相同值；
- DWT/DCT 会再把计算结果向上取到 2 的幂，DWT 最少 8 点，DCT 最少 16 点；
- FLAC 使用计算结果作为 block size，最少 16 点。

常见换算示例：

| 采样率 | `segment_duration_sec` | Segment 样本数 | 近似时间跨度 |
| ---: | ---: | ---: | ---: |
| 250 Hz | 1.0 s | 250 | 1.0 s |
| 512 Hz | 1.0 s | 512 | 1.0 s |
| 1000 Hz | 0.5 s | 500 | 0.5 s |
| 未知 | 任意正值 | 250 fallback | 无法从采样率精确换算 |

#### 6.2.3 Delta+BitPack 的 EDBS 分段格式

`int16` 和 `int24/int32` 的 Delta+BitPack 首先按上述样本数切段。Chunk 不超过一个 Segment 时直接保存单段裸 payload；只有超过 Segment 长度时才增加 `EDBS` 容器：

```text
EDBS segmented payload
├── Magic                 4 B   "EDBS"
├── SegmentCount          u32
└── repeated SegmentCount times
    ├── NumSamples        u32
    └── DeltaBitPackBlob  variable
```

EDBS 不保存显式 offset 表。解码器从前向后读取每段 `NumSamples`，再从段内 bit width 推导 blob 长度，因此可以扫描并跳过与查询范围无交集的段，而不对这些段执行 Delta 还原。

每个 Segment 的 Delta+BitPack 都重新保存首值并重新计算 bit width：

```text
int16 segment blob
├── FirstValue  int16, 2 B
├── BitWidth    u8,    1 B
└── Packed signed deltas for samples[1:]

int32-hosted int24 segment blob
├── FirstValue  int32, 4 B
├── BitWidth    u8,    1 B
└── Packed signed deltas for samples[1:]
```

编码步骤是：

1. 计算相邻样本差值 `delta[i] = sample[i] - sample[i-1]`；
2. 找到该 Segment 的最大绝对 delta；
3. 以“幅值位数 + 1 个符号位”得到统一 `BitWidth`；全零 delta 的 width 为 0；
4. 将所有 delta 按二进制补码连续 bit-pack；
5. 下一 Segment 重新从自己的 `FirstValue` 开始，不依赖上一段。

独立重置有三个效果：

- 一个运动伪迹、饱和跳变或电极瞬变只会抬高所在 Segment 的 bit width，不会放大整个 10 秒 Chunk；
- 范围读取只需解压覆盖 `[start,end)` 的 Segment；
- 任一 Segment 都有独立首值，解码不需要从 Chunk 第一个样本开始累计 delta。

代价是 EDBS 固定 8 B，加上每段 4 B 样本数，以及每段自己的 3 B（int16）或 5 B（int32）首值/width 头。Segment 太短会增加 header 比例和候选比较成本；太长则更容易被局部异常拉高 bit width，并扩大范围读取的最小解码量。

#### 6.2.4 Segment 范围解码路径

查询先把绝对样本范围换算为 Chunk 内部的 `sampleStart/sampleEnd`，再进入 codec：

```text
SSTable Block Index 定位 Block
  -> Chunk Header 得到 StartIndex 和 NumSamples
  -> 绝对查询范围换算成 Chunk 内 [sampleStart, sampleEnd)
  -> 扫描 EDBS Segment 元数据
  -> 跳过完全位于范围外的 Segment blob
  -> 仅 Delta 解码相交 Segment
  -> 截取首尾 Segment 的局部区间并拼接
```

如果 Delta+BitPack payload 又被 LZ4/Zstd 包装，读取时需要先解压整个二级包装，得到完整 EDBS 内层，然后才能按 Segment 选择性做 Delta 解码。因此 Segment 能减少 Delta 重建工作和输出分配，但不能让一个单体 LZ4/Zstd payload 直接从中间开始解压。

#### 6.2.5 其他 codec 如何使用分段

| Codec | 分段方式 | 是否受 `segment_duration_sec` 影响 | 范围读取特点 |
| --- | --- | --- | --- |
| Delta+BitPack | EDBS，按采样率换算 | 是 | 跳过无关 Segment，只解相交段 |
| DWT 有损 | 按时长换算后向上取 2 的幂，每段系数独立量化并单独 Zstd | 是 | 当前解码入口重建完整 Chunk，再由上层截取范围 |
| DCT 有损 | 按时长换算后向上取 2 的幂，每段独立保留高幅值系数并单独 Zstd | 是 | 当前解码入口重建完整 Chunk，再由上层截取范围 |
| 单/多通道 FLAC | FLAC frame/block size 使用 Segment 样本数 | 是 | 逐 frame 扫描，跳过查询范围前的 frame |
| Predictive Rice | 固定 256 样本 Partition | 否 | 每个 Partition 有首值、predictor、Rice `k` 和 byte length，只解相交 Partition |
| Multi-Channel/Graph Rice | 每通道或通道残差使用 Predictive Rice | 否 | 只解目标区间所需的参考/父通道 Partition |
| FrameBitPack | 整个 Chunk 一个 base + bit width | 否 | 可直接从目标 bit offset 读取范围 |
| Gorilla XOR、Simple8b、Event 字典 | 当前没有基于该全局 Segment 的外层切分 | 否 | 当前对应读取路径通常先解完整 Chunk |
| WavPack | 使用 WavPack 自己的块结构 | 否 | 由 WavPack range decoder 处理 |

Predictive Rice 的 Partition 与 EDBS Segment 目标类似，但配置不同。每个 256 样本 Partition 会在 previous、linear、zero 三种 predictor 中选择残差 bit 成本最低者，再选择 Rice 参数 `k`；Partition Header 保存样本数、predictor、`k`、payload byte length 和首值，因此可以直接跳过不相交 Partition。

#### 6.2.6 Segment 与二级压缩、Best 策略的关系

Segment 是信号编码的一部分，候选选择在它之后进行：

```text
int16/int24 samples
  -> 按 Segment 生成 EDBS Delta+BitPack 候选
  -> 可选将整个 EDBS payload 包装为 LZ4 或 Zstd
  -> 同时尝试 Predictive Rice / FLAC / WavPack 等候选
  -> 按完整 payload 字节数选择最小者
```

所以 `CompressAlgo=DeltaBitPack` 表示 Chunk 保存 EDBS 或兼容的单段裸 Delta blob；`CompressAlgo=LZ4/Zstd` 在整数 PCM 路径表示内层仍是 EDBS/Delta+BitPack。最终如果 Best 选择了 Rice、FLAC、WavPack 或跨通道 Bundle，EDBS 候选不会写入文件，但 `segment_duration_sec` 仍可能影响 FLAC frame 大小。

### 6.3 跨通道 Bundle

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

### 6.4 可选有损压缩

`import_lossy_codec` 可配置：

- `dwt`：Haar DWT、阈值和量化，适用于 `int16/int24`；
- `dct`：DCT-II 后保留部分系数，适用于 `int16/int24`；
- `uv1`、`uv0.1`、`uv0.01`、`uv0.001`：把指定值作为 µV 量化精度，自动以其一半作为最大绝对误差，确定居中偏移、量化步长和 INT16/INT24 表示，支持 `float32` 与 `float64`。

启用有损模式会关闭跨通道 bundle。UV 量化只接受 `FLOAT32/FLOAT64` 导联；整数 ADC 导联不能使用 UV 模式。默认是 `none`，即全链路无损。

未启用有损模式时，Best 仍会优先尝试无损浮点整数化。只有当 `ScaleFactor/Offset` 映射对本 Chunk 的每个样本都能逐位还原且整数载荷小于原始浮点载荷时才采用；否则自动回退 Gorilla/raw，不改变数据精度。

## 7. LSM 各层如何存储

| 层级 | 产生方式 | 物理位置与格式 | 文件组织 | 压缩策略 | 生命周期 |
| --- | --- | --- | --- | --- | --- |
| WAL | 实时写入先行追加 | `<data_dir>/wal/<study_id>/*.wal` | 每样本一条带 Sequence 和 CRC 的记录 | 不压缩 | SSTable 发布、MemTable 清空后 Checkpoint 并清理 |
| MemTable | WAL 成功后写入 | 进程内存，按 Study 独立 | 默认 1 active + 1 immutable；每表为 `channel_id -> records/typed batch skip list` | 不压缩 | active 达容量后切换，immutable 后台 Flush；槽位耗尽时写入背压 |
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

当前 compaction 的通道合并分支覆盖 `int16`、`int24`、`float32`、`float64` 和 `int64`。合并时保留每个 Chunk 的真实 `StartIndex`，按新文件/新批次覆盖旧值，并把带缺口的数据重新组织为多个连续 Span。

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
  memtable_size: 67108864
  memtable_count: 2
  flush_block_codec: lz4
  import_block_codec: best
  compact_block_codec: zstd
```

`db.Open` 构造 MemTableManager 时传入 `WindowDurationMs` 和 `FlushBlockCodec`；EDF/BDF 导入独立使用 `ImportWindowDurationMs`、`ImportBlockCodec` 和导入有损配置。实时 TCP Flush 默认保持无损，不会继承文件导入的有损设置。

`memtable_count` 统计 active 和 immutable 的总数，默认值 2 与常见 LSM 的双 write-buffer 配置一致。增加数量可以吸收更长的 flush 尾延迟，但每个 Study 的内存上限也会近似按 `memtable_size * memtable_count` 增长。

WAL 每次写入或批量写入完成后会 flush 并同步文件；当前 segment 达到 64 MiB 后关闭并轮转到下一个编号文件。MemTable checkpoint 只删除最大 Sequence 已完全被发布 SSTable 覆盖的 WAL 文件。

## 11. 代码索引

| 主题 | 实现位置 |
| --- | --- |
| 实时写入口 | `eegdb-storage/internal/db/signal_write.go` |
| Ring Buffer | `eegdb-storage/internal/engine/ringbuf/manager.go`、`eegdb-storage/internal/db/db_ringbuf.go` |
| WAL 和恢复 | `eegdb-storage/internal/engine/wal.go`、`eegdb-storage/internal/db/recovery.go` |
| MemTable 和 Flush | `eegdb-storage/internal/engine/memtable.go`、`eegdb-storage/internal/db/flush.go` |
| SSTable 布局与写入 | `eegdb-storage/internal/sstable/layout.go`、`eegdb-storage/internal/sstable/writer.go` |
| Chunk 与 Bundle 压缩 | `eegdb-storage/internal/sstable/chunk_codec.go`、`eegdb-storage/internal/sstable/bundle.go` |
| Segment 配置与 EDBS | `../eegdb-codec/internal/codec/segment/`、`../eegdb-codec/internal/codec/signal/deltabp/segmented.go` |
| Rice Partition | `../eegdb-codec/internal/codec/signal/rice/rice.go` |
| 分层合并 | `eegdb-storage/internal/engine/compaction/compact.go`、`eegdb-storage/internal/db/compaction.go` |
| 元数据原子发布 | `eegdb-storage/internal/meta/storage.go`、`eegdb-storage/internal/meta/migrate.go` |
| EDF/BDF 直接导入 | `eegdb-storage/internal/ingest/edf.go`、`eegdb-storage/internal/ingest/import_resume.go` |
| 冷存储 | `eegdb-storage/internal/db/db_cold.go`、`eegdb-storage/internal/coldstorage/` |
