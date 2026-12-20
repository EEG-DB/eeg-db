<a id="eegdb-数据写入与-lsm-落盘流程"></a>

# EEGDB 数据写入与 LSM 落盘流程 / EEGDB write path and LSM persistence

本文以当前代码实现为准，说明 EEGDB 的脑电信号如何从写入接口进入 WAL、MemTable 和分层 SSTable，压缩在何处发生，以及 L0、L1、L2 和冷存储分别保存什么。各层的实现入口列于文末代码索引。

This document traces EEG signals from the write interface through WAL, MemTable, and tiered SSTables. It explains where compression occurs and what is stored in L0, L1, L2, and cold storage. Implementation entry points are listed in the code index at the end.

<a id="1-先理解-eegdb-的数据结构特点"></a>

## 1. 先理解 EEGDB 的数据结构特点 / 1. Understand the data structure characteristics of EEGDB

EEGDB 的信号存储不是任意 `key -> value` 的键值 LSM，而是针对 EEG 数据做了以下约束和优化：

The EEGDB signal storage is not a key value of any `key -> value` LSM, but the following constraints and optimizations have been made for EEG data:

- **Study 是隔离单元**：WAL、MemTable、SSTable 引用和 compaction 都按 `study_id` 管理。<br>**Study is the isolation unit**: WAL, MemTable, SSTable references and compaction are managed by `study_id`.
- **Channel 是列**：一个 Study 有固定的 `ChannelDef` 列表；每个通道记录类型、采样率、量纲、数字/物理范围和换算参数。<br>**channel is a column**: A Study has a fixed `ChannelDef` list; the type of record, sampling rate, schematic, numerical/physical range and conversion parameters for each channel.
- **SampleIndex 是排序坐标**：信号按通道内从 0 开始的 `SampleIndex` 排序，而不是为每个样本重复保存时间戳。时间可由 Study 起始时间、采样率和样本序号推导。<br>**SampleIndex is the sorting of**: The signal is sorted by `SampleIndex` starting from 0 in the channel, rather than saving the time stamp for each sample. Time can be extrapolated by Study start time, sampling rate and sample serial number.
- **连续批次是主要形态**：`ColumnChunk` 表示一个通道从 `StartIndex` 开始的连续数组，支持 `int16`、24 位有效值的 `int32`、`float32`、`float64` 和 `int64`。<br>**The continuous batch is the main pattern**: `ColumnChunk` It means a channel from `StartIndex` Start of a series of consecutive numbers, support `int16` 24-bit active value `int32` 、 `float32` 、 `float64` and `int64` 。
- **时间块内按通道列式存放**：一个 SSTable Block 覆盖一个样本区间，内部包含多个通道 Chunk；这既支持只读某个通道，也允许对时间对齐的多通道联合压缩。<br>The **time block houses**: A SSTable Block covers a sample area and contains multiple channels, Chunk; this supports read-only only one channel and allows for joint compression of multichannels aligned to the time.
- **不同采样率可共存**：每个 Chunk 保存相对 Block 起点的 `SampleStartOffsetInWindow` 和自己的样本数，Block 大小上限按各通道采样率换算。<br>The different **sampling rates can coexist with**: each chunk saves `SampleStartOffsetInWindow` and its own number of samples relative to the Block starting point, with the upper limit of the Block size converted to the sample rate for each channel.
- **元数据与信号分离**：Study、Channel、Event、SSTable 引用、tombstone 等保存在 SQLite；密集信号保存在 `.edb` SSTable。当前事件写入走 SQLite，不经过信号 LSM。<br>**metadata separated from signals**: Study, Channel, Event, STable Quote, Tombstone et al. stored in SQLite; Intensive Signals saved in `.edb` SSTable. Current event writes on SQLite without signal LSM.

因此，EEGDB 中可以把信号的逻辑键理解为：

Thus, the logical key of a signal can be understood in EEGDB as:

```text
(study_id, channel_id, sample_index) -> typed sample value
```

其中 `study_id` 决定独立的写入和合并范围，`channel_id + sample_index` 决定 SSTable 内的列和顺序。

In which `study_id` decides on the scope of independent writing and consolidation, `channel_id + sample_index` determines the column and order in STtable.

<a id="11-study顶层逻辑聚合与隔离边界"></a>

### 1.1 Study：顶层逻辑聚合与隔离边界 / 1.1 Study: Top-level logical aggregation and separation of borders

`Study` 表示一次 EEG 记录实体，也是写入、查询、恢复、压缩合并和删除的隔离边界。它包含以下几组内容：

`Study` indicates an EEG recording entity and is also written, searched, restored, compressed and removed from the quarantine boundary. It contains the following groups:

- **身份与目录信息**：`StudyID`、名称、创建时间、`SubjectID`、`PatientID`；<br>**identity and directory information**: `StudyID`, name, date of creation, `SubjectID`, `PatientID`;
- **信号范围摘要**：`StartIndex`、`EndIndex`、`NumSamples`；<br>**signal range summary**: `StartIndex`, `EndIndex`, `NumSamples`;
- **可检索属性**：实验室、负责人、设备、范式、群体、条件、Session、伦理审批及自定义键值；<br>**searchable attribute**: Laboratory, manager, equipment, paradigm, group, conditions, session, ethical approval and custom keys;
- **通道清单**：固定的 `[]ChannelDef`，描述 Study 内每一列信号；<br>**Channel List**: Fixed `[]ChannelDef`, describing each of the columns in Study;
- **事件与试次语义**：事件独立保存，通过 `study_id` 归属 Study，查询时可进一步按 `trial_id` 聚合为 Trial；<br>**Event and trial syntax**: event saved independently, by `study_id` attributed to Study, you can press further when searching `trial_id` Convergence as Trial;
- **采集与导入信息**：记录起始时间、EDF Data Record 时长、源格式与格式告警；<br>**collecting and importing information**: Recording the start time, EDF Data Record length, source format and format of alarms;
- **源文件溯源**：原文件名、URI、SHA-256、大小、修改/导入时间、导入者和软件版本；<br>(a) **source file retroactive**: original file name, URL, SHA-256, size, modification/import time, importer and software version;
- **物理信号引用**：活动或 tombstone 状态的 `SSTableRef`。物理路径属于内部存储信息，不进入公共 Study 元数据投影。<br>**physical signal refers to**: `SSTableRef` in active or tombstone state. The physical path is an internal storage of information and does not enter the public Study metadata projection.

逻辑上可以把它看成下面的聚合：

Logically, you can see it as a fusion of:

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

Physically, Study is not sequenced into a large object. SQLite breaks it down to `studies`, `study_attrs`, `study_channels`, `study_events`, `study_source_files`, `study_sstable_files`, `quality_annotations` and `quality_summaries`, with intensive samples located in `.edb` files. The sections are linked to `study_id`. This way the directory search does not need to read letter files, nor does the link need to load events and all properties.

读取侧为不同用途提供较小投影：公共 `StudyMetadata` 不暴露服务器本地路径、事件行和 SSTable 引用；`SignalManifest` 只包含样本边界、通道定义和 SSTable 引用；恢复流程只加载 `StudyID + Channels`。通道 schema 创建后不可通过元数据更新接口修改，避免已有样本与解释规则失配。

Read side provides a smaller projection for different uses: public `StudyMetadata` does not expose the server ' s local path, event line and SSTable references; `SignalManifest` contains only sample boundaries, route definitions and STtable references; recovery process loads only `StudyID + Channels`. Channel schema cannot be modified by metadata update interface when created to avoid mismatches between existing samples and interpretation rules.

<a id="12-studyattrs可检索实验属性"></a>

### 1.2 StudyAttrs：可检索实验属性 / 1.2 StudyAttrs: Retrievable experimental properties

`StudyAttrs` 的标准字段包括 `Lab`、`PrincipalInvestigator`、`DeviceType`、`DeviceSerial`、`SamplingRate`、`Paradigm`、`Population`、`Condition`、`Session` 和 `EthicsApproval`，并允许 `Custom map[string]string` 扩展。保存时标准字段与自定义字段都展平为 `attr_key -> attr_value` 行，并对键值建立索引，因此可以在不修改表结构的情况下增加项目特有属性。这里的 `Session` 当前是 Study 的检索属性，不是拥有独立生命周期的子实体。

`StudyAttrs` Standard fields include `Lab` 、 `PrincipalInvestigator` 、 `DeviceType` 、 `DeviceSerial` 、 `SamplingRate` 、 `Paradigm` 、 `Population` 、 `Condition` 、 `Session` and `EthicsApproval` , and allow `Custom map[string]string` Expands. Standard fields and custom fields are equalised to `attr_key -> attr_value` Lines and index key values so that item-specific properties can be added without changing the table structure. `Session` It is currently the status of the Study search, not a sub-entity with an independent life cycle.

<a id="13-channeldefstudy-内固定的信号列定义"></a>

### 1.3 ChannelDef：Study 内固定的信号列定义 / 1.3 CannelDef: Fixed signalling column definition in Study

每个 `ChannelDef` 由 `ChannelID` 唯一定位，包含标签、通道类型、单位、数据类型、采样率、每 Record 样本数、物理/数字范围、`ScaleFactor`、`Offset`、传感器和预滤波信息。它同时承担三项职责：写入时校验通道和样本类型；SSTable Writer 构造 256 B Channel Directory；读取或导出时将数字值解释为正确单位和物理量。不同通道可有不同采样率，但同一通道的样本以自己的 `SampleIndex` 连续递增。

Each `ChannelDef` is uniquely located by `ChannelID`, which contains labels, channel type, unit, data type, sampling rate, number of samples per recod, physical/digital range, `ScaleFactor`, `Offset`, sensor and prefiltration information. It also has three duties: to write the path and sample type at the time; STable Writer tectonic 256 B Channel Directory; to interpret numerical values as the right unit and physical amount when reading or exporting. Different channels have different sampling rates, but samples from the same route are increasing on a continuous basis with their own `SampleIndex`.

<a id="14-event-与-trial时间语义层"></a>

### 1.4 Event 与 Trial：时间语义层 / 1.4 Event and Trial: Time Semantic Layer

`Event` 包含事件 ID、类型、微秒级 onset/duration、通道范围、code、描述、`trial_id`、来源、置信度和自定义属性。事件类型为 stimulus、response、artifact 或 marker；`ChannelID=0xFFFF` 表示全局事件。事件写入 SQLite 的 `study_events`，不进入信号 WAL、MemTable 或 `.edb` Chunk。

`Event` contains event ID, type, microsecond inset/duration, channel range, code, description, `trial_id`, source, confidence and custom attributes. Event types are stimulus, response, artifact or marker; `ChannelID=0xFFFF` represent the global event. The event is written in SQLite 's `study_events` and does not enter a signal WAL, Memtable or `.edb` Chunk.

`Trial` 不是独立持久化表，而是把同一 `trial_id` 的事件按时间聚合得到的查询视图。它组织 stimulus、response、marker、artifact 和完整事件序列，并可计算反应时间、正确性、条件及试次属性。

`Trial` is not an independent permanence table, but a time-based search view of the same `trial_id` event. It organises stimulus, response, marker, artifact and complete sequence of events, which calculates response times, correctness, conditions and test properties.

<a id="15-columnchunkblock-与多采样率组织"></a>

### 1.5 ColumnChunk、Block 与多采样率组织 / 1.5 ColumnChunk, Block and Multiple Sample Rates Organization

`ColumnChunk` 是写入 SSTable 前的单通道连续数组，保存 `ChannelID`、`DataType`、`StartIndex`，以及与类型匹配的一个样本切片。Block 是文件中的时间范围容器：相同起点附近的多个通道 Chunk 按 `channel_id` 排列在同一 Block。Chunk 的 `SampleStartOffsetInWindow` 和样本数独立保存，因此不同采样率通道不必拥有相同的数组长度。索引缺口会切出新的连续 Span，而不会用虚构样本填充。

`ColumnChunk` is a single-channel series written before SSTable, which preserves `ChannelID`, `DataType`, `StartIndex`, and a sample slice that matches the type. Block is a time-frame packaging in a file: several channels near the same starting point are arranged according to `channel_id` for the same Block. Chunk ' s `SampleStartOffsetInWindow` and sample numbers are independently preserved, so different sampling rate paths do not need to have the same number length. The index gap cuts out new continuous Span instead of filling them with fiction samples.

<a id="16-sstableref逻辑-study-到物理文件的桥梁"></a>

### 1.6 SSTableRef：逻辑 Study 到物理文件的桥梁 / 1.6 SSTableref: Logic Studi to Bridge to Physical Files

`SSTableRef` 记录文件路径、Shard、样本索引范围、Block 数、大小、LSM Level、冷存储 `RemoteKey`、创建时间和 tombstone 状态。查询先用这些引用筛选可能命中的文件，再读取 `.edb` 内部索引。Flush 或 compaction 都遵循“先完整写新文件，再用 SQLite 事务发布引用”的顺序；旧引用先标记 tombstone，宽限期后才物理删除。

`SSTableRef` records the file path, Shad, sample index range, Block number, size, LSM Level, cold storage `RemoteKey`, creation time and tombstone state. Query uses these references first to screen potentially hit files and then read `.edb` internal indexes. Flush or regulation follows the order of "preliminating new files before publishing references in SQLite; old references mark tombstone after a broad period".

<a id="17-walmemtable-与-sstable-的职责边界"></a>

### 1.7 WAL、MemTable 与 SSTable 的职责边界 / 1.7 WAL, MEMTable and SSTable 's functional boundaries

这三种结构保存的是同一信号在不同生命周期阶段的表示：WAL 是按 Sequence 排列的恢复日志；MemTable 是按 Study、通道、类型组织的内存聚合；SSTable 是按 Block/Chunk 编排、带索引和压缩的不可变文件。WAL 和 MemTable 不保存完整 Study 元数据，只携带定位样本所需的 Study、Channel、Index、类型和值；通道解释规则从 SQLite 中的 Channel Manifest 取得。

The three structures saves the same signals at different stages of the life cycle: WAL is a recovery log arranged by Sequence; MemTable is an RAM aggregation by Study, channel, type organization; SSTable is a non-variable file organized, indexed and compressed by Block/Chunk. WAL and MemTable do not save complete Study metadata but carry only the Studi, Channel, Index, type and value required to locate the sample; Channel Interpretation Rules are obtained from Channel Manifest in SQLite.

<a id="18-质量结构标注与汇总分离"></a>

### 1.8 质量结构：标注与汇总分离 / 1.8 Quality structure: separation of labels from aggregation

`QualityAnnotation` 描述某 Study、可选通道及样本/时间范围内的质量问题，保存类型、严重度、置信度、来源、算法版本、指标和人工复核信息。`QualitySummary` 是按 Study/通道维护的聚合统计，用于快速显示标注数、坏样本数、最差严重度和最近扫描信息。质量数据与原始信号分离，既不会改写样本，也不会参与 LSM compaction；质量检测产生的 artifact 还可以用约定来源镜像为 Event。

`QualityAnnotation` describes the quality problems of a Study, an optional channel and within a sample/time frame. The type of preservation, severity, confidence, source, algorithm version, indicator and manual review information. `QualitySummary` is aggregated statistics maintained by Study/channel that are used to quickly display labels, bad samples, worst severeness and recent scan information. The quality data are separated from the original signal and do not rewrite samples or participate in LSM control; the quality test produces an artifact and can also use the specified source mirror as Event.

<a id="2-总体流程"></a>

## 2. 总体流程 / 2. Overall process

```mermaid
flowchart TD
    A[实时/API/TCP 连续样本] --> V[校验 Study、Channel 和 DataType]
    V --> W[先追加 WAL]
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

EDF/BDF import access from "Coding by Time Block": it directly generates L0 SSTable, does not write real time WAL and does not enter MemTable.

<a id="3-实时写入从接口到-wal-和-memtable"></a>

## 3. 实时写入：从接口到 WAL 和 MemTable / 3. Real-time writing: From interface to WAL and MemTable

<a id="31-写入入口与校验"></a>

### 3.1 写入入口与校验 / 3.1 Writing access and verification

主要入口位于 `eegdb-storage/internal/db/signal_write.go`：

The main entrance is at `eegdb-storage/internal/db/signal_write.go`:

- `WriteSample`：写一个 `int16` 样本；<br>`WriteSample`: Write a `int16` sample;
- `WriteSampleBatch`：写带显式索引的 `int16` 批次；<br>`WriteSampleBatch`: batch of `int16` with a visible index;
- `WriteContinuousBatch`：写连续的 typed batch。<br>`WriteContinuousBatch`: continuous typed watch.

写入前会读取 Study 的通道定义，检查通道是否存在，并保证写入 `DataType` 与 `ChannelDef.DataType` 一致。连续 typed batch 还会校验切片类型和长度。

Reads the Study channel definition before writing, checks if a channel exists and ensures that it is written to `DataType` in line with `ChannelDef.DataType`. Continuous typed watch also verifies the type and length of the slice.

<a id="32-wal先记录再修改-memtable"></a>

### 3.2 WAL：先记录，再修改 MemTable / 3.2 WAL: Record and modify MemTable

实时写入先追加到 `<data_dir>/wal/<study_id>/NNNNNN.wal`，每次写入请求结束时刷新缓冲并同步文件，然后更新 MemTable。达到内存阈值后触发落盘。单点写入使用单条记录，批量接口使用 `WB01` 帧，每帧最多 65,536 个样本。

Realtime writes append to `<data_dir>/wal/<study_id>/NNNNNN.wal`. Each request flushes and syncs the file before updating the MemTable. The memory threshold triggers a flush. Single writes use individual records. Batch APIs use `WB01` frames with up to 65,536 samples each.

每帧保存首个逻辑序号、起始索引、通道、类型、标志、样本数、Study ID、原始数字值及 CRC32。连续索引由起点推算，跳跃或乱序的索引逐个保存。INT16、INT24、Float32、Float64 和 INT64 每点分别占 2、3、4、8、8 字节。批量写入不跨请求等待拼批。

Each frame stores the first logical sequence, starting index, channel, type, flags, sample count, Study ID, digital values and CRC32. Contiguous indices are implicit. Sparse or unordered indices are stored explicitly. INT16, INT24, Float32, Float64 and INT64 use 2, 3, 4, 8 and 8 bytes per sample. Writes do not wait for other requests to fill a batch.

恢复时按样本序号跳过检查点之前及等于检查点的部分。批量帧校验失败或截断会让恢复返回错误。新版本可读取原有单点记录，回退到不支持批量帧的版本前须先完成落盘并确认没有待回放的批量 WAL。

Recovery skips samples at or below the checkpoint, even inside a frame. A corrupt or truncated batch frame fails recovery. The reader accepts previous single-sample records. Before downgrading to a reader without batch support, flush and confirm that no batch WAL remains to replay.

<a id="33-memtable按-study通道和类型组织"></a>

### 3.3 MemTable：按 Study、通道和类型组织 / 3.3 MemTable: organized by Study, channel and type

每个 Study 默认维护 2 个 MemTable：1 个 active MemTable 接收写入，最多 1 个 immutable MemTable 等待或正在刷盘。`memtable_count` 可以增加总数，但不得小于 2。单个 MemTable 内部有两类容器：

Each Study default is maintained by 2 MemTables: 1 action memTable received for writing, up to 1 immutable memtable waiting or brushing. `memtable_count` can increase the total number but not less than 2. There are two types of containers within a single MemTable:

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

`records` Sorts before Flush by `SampleIndex`; continuous typed watch inserts jumpsheets by `start_index` and can arrive in a disorderly order. Retransmitting from the same starting point replaces an old batch with data overloading of overlapping samples after arriving at different starting points. Query and Flush group up to one or more consecutive Span on the true index, maintaining the index gap as independent Span. MemTable also serves thermal data query and pre-closure aggregation.

active 达到 `memtable_size` 后会原子切换为 immutable，并立即创建新的 active，因此 SSTable 编码和发布不会阻塞下一代正常写入。immutable 槽位全部占满且新 active 也已满时，写入会等待最老的 immutable 完成，以限制内存占用。查询按“最老 immutable → 最新 immutable → active”的顺序合并尚未落盘的数据。

Active Reach `memtable_size` After the atom is converted to immutable and a new active is created immediately, so the SSTable encoding and release will not block the next generation to write properly. The immutable slot is fully occupied and the new activity is completed, writing will wait for the oldest immutable to be completed to limit the memory occupation. The query consolidates the undefeated data in the order of "oldest immutable <unk> the latest immutable action".

<a id="4-flushmemtable-如何生成-l0-sstable"></a>

## 4. Flush：MemTable 如何生成 L0 SSTable / 4. Flush: MemTable How to Generate L0 STtable

Flush 可由以下条件触发：

Flush may be triggered by:

- MemTable 估算容量达到 `memtable_size`；<br>MemTable estimated capacity to `memtable_size`;
- 后台 `flush_interval` 到期；<br>Backstage `flush_interval` expires;
- 显式调用 `FlushMemTable`；<br>Visible call `FlushMemTable`;
- 数据库正常关闭或备份前主动 Flush。<br>Active Flush before the database is routinely closed or backed up.

处理次序刻意保证可恢复性：

The sequence of treatment is designed to ensure restorativeness:

1. 获取 Study 的 Channel Manifest；<br>Get the Channel Manifest of Study;
2. 按通道采样率把连续数据切成不超过配置时长的 Span，索引缺口会产生新 Span；<br>Span, which cuts the continuous data to no longer than the duration of the configuration by the channel sampling rate, will create a new Span for index gaps;
3. 相同 `blockStart` 的不同通道组成一个 Block，Chunk 按 `channel_id` 排序；<br>(a) The same `blockStart` different channels form a Block, Chunk sorted by `channel_id`;
4. Writer 对 Chunk 编码，写完 Header、数据块、索引、Bloom 和 Footer，并 `fsync` 文件；<br>Writer Encoding for Chunk, finish writing Header, Data Blocks, Indexes, Bloom and Footer, and `fsync` files;
5. 构造 `SSTableRef{Level: 0}`，在 SQLite 事务中发布文件引用并推进 Study 高水位；<br>Construct `SSTableRef{Level: 0}` to publish document references and advance the Study high water level in SQLite;
6. 发布成功后从 immutable 队列移除这一代 MemTable；<br>Remove this generation from the immutable queue after a successful release;
7. 最后把 WAL checkpoint 精确推进到该代 MemTable 的最大 Sequence，只删除完全被覆盖的 `.wal` 文件；新 active 对应的 WAL 仍保留。<br>Finally push WAL checkpoint accurately to the largest Sequence of this generation MemTable, only delete `.wal` files that are fully covered; the new active WAL remains.

如果第 6 步发布失败，新 `.edb` 会被删除，MemTable 和 WAL 保留。若在发布前崩溃，WAL 可回放；若在发布后、Checkpoint 前崩溃，查询侧和 compaction 的高水位逻辑负责处理可能的重叠数据。

If step 6 release fails, the new `.edb` will be deleted, MemTable and WAL will be retained. If you crash before publication, the WAL can play back; if you collapse after posting, before Checkpoint, search side and control high-level logic to handle possible overlapping data.

<a id="5-sstable-的物理存储特点"></a>

## 5. SSTable 的物理存储特点 / Physical storage characteristics of SSTable

L0、L1 和 L2 使用相同的 `.edb` v1 文件格式，Level 保存在 SQLite 的 `SSTableRef` 中，不写入另一套文件布局。

L0, L1 and L2 use the same `.edb` v1, Level saves it in SQLite 's `SSTableRef` and does not write to another file layout.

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

CHUNK Header saves `DataType`, eventually `CompressAlgo`, sample numbers, pre- and post-compression sizes, `SampleStartOffsetInWindow` and CRC16. `WindowStartOffsetUS` is a microsecond shift relative to the start time of Study `T₀`; the deviation of Chunk is based on the number of samples in that channel. Block also has CRC32 and File Header as well as CRC32, which forms the three-tier completeness check for Chunk, Block, File Header.

读取时先用 SQLite 的 `SSTableRef.IndexRange` 排除无关文件，再用文件内 Channel/Block Index 和 Bloom Filter 缩小到相关块。小于 64 MiB 的文件整体读入内存，大文件使用只读 mmap；支持范围解码的 codec 只解目标样本段。

Read with SQLite 's `SSTableRef.IndexRange` to exclude unrelated files, then shrink to the relevant blocks in the files Channel/ Block Index and Bloom Filter. Documents smaller than 64 MiB read memory as a whole and large files use read-only mamp; codec that supports range decode only target sample segments.

<a id="6-压缩流程"></a>

## 6. 压缩流程 / 6. Compression process

压缩发生在 SSTable Writer 写 Chunk 时，而不是写 WAL 或 MemTable 时。整体顺序是：

Compression occurs when SSTable Writer writes Chunk instead of WAL or MemTable. The whole order is:

```text
typed samples
  -> 按 codec Segment/Partition 切分
  -> 单通道信号编码
  -> 可选 LZ4/Zstd 二级包装或格式编码候选
  -> 可选多通道 Bundle 候选
  -> 只在结果更小时采用候选
  -> 将最终 algo + payload 写入 Chunk
```

<a id="61-按数据类型的编码"></a>

### 6.1 按数据类型的编码 / 6.1 Coding by data type

| 数据类型<br>Data Type | 单通道编码<br>Single channel encoding | 可选二级/候选策略<br>Optional Level II/Possibility Strategy |
| --- | --- | --- |
| ADC `int16` | 分段 Delta+BitPack<br>Delta+BitPack | LZ4、Zstd；`smallest` 还比较 Predictive Rice、AdaptivePCM、FLAC、WavPack<br>LZ4, Zstd; `smallest` also compares Predictive Rice, Adaptive PM, FLAC, WavPack |
| ADC RAW `int24` | 在 `int32` 宿主中编码，落盘未压缩大小按 3 B/样本计算；分段 Delta+BitPack<br>Encoding in `int32` host, the uncompressed size of the pallet is calculated at 3B/samples; subsection Delta+BitPack | 与 `int16` 相同，并额外比较 FrameBitPack<br>Same as `int16` and extra-comparison |
| `float32` | 优先按通道 `ScaleFactor/Offset` 做逐位可逆仿射整数化；不成立时回退 Gorilla XOR<br>Prioritize reversible integers by channel `ScaleFactor/Offset`; back if not valid Gorilla XOR | 整数化后复用 PCM Smallest；Gorilla 可用 LZ4 或 Zstd；可选误差约束 µV 量化<br>Renumber PCM Smallest after integer; Gorilla can be quantified by LZ4 or Zstd; optional error limit μV |
| `float64` | 优先按通道 `ScaleFactor/Offset` 做逐位可逆仿射整数化；不成立时回退 Gorilla XOR<br>Prioritize reversible integers by channel `ScaleFactor/Offset`; back if not valid Gorilla XOR | 整数化后复用 PCM Smallest；Gorilla 可用 LZ4 或 Zstd；可选误差约束 µV 量化<br>Renumber PCM Smallest after integer; Gorilla can be quantified by LZ4 or Zstd; optional error limit μV |
| `int64` | Delta + 简单8b<br>Delta-of-Delta + Simple8b | LZ4 或 Zstd<br>LZ4 or Zstd |
| Event Chunk | 字典/RLE<br>Dictionary/RLE | LZ4 或 Zstd；但当前业务事件实际写入 SQLite<br>LZ4 or Zstd; but current business events are actually written to SQLite |

`BlockCodecFast`、`BlockCodecBalanced`、`BlockCodecSmallest` 是三档自适应模式：分别偏向编码速度、综合收益和最小 payload。LZ4/Zstd 包装只有在“压缩结果 + 4 字节内层长度”仍比原信号 payload 更小时才会保留，否则继续使用内层编码。

`BlockCodecFast`, `BlockCodecBalanced`, `BlockCodecSmallest` is the third set of self-adaptation models: preference is given to coding speeds, combined benefits and minimum payload. LZ4/Zstd packaging will only be retained for more than an hour if the "compressed result + 4 byte inner layer" is not retained than the original signal payload, otherwise the inner layer code will continue to be used.

Smallest 选择器支持两种确定性策略：`smallest` 始终选择最短 payload，适合 L2 归档；`balanced` 只有在较慢候选同时节省至少 5% 和 256 bytes 时才升级，适合导入路径。稳定流会复用上次胜者，并根据胜者与次优候选的差距按 16/64/256/1024 块动态安排完整审计；画像漂移、块形状变化或安全基线失败会立即重新评估。候选探索使用有界 worker，避免并发导入时为每个块同时启动全部编码器。

Smallest Selector supports two certainty strategies: `smallest` always chooses the shortest payload for the L2 archive; `balanced` only upgrades when a slower candidate saves at least 5% and 256 bytes, which is suitable for the import path. The stabilization stream will revert to the previous winner and set a full audit of 16/64/256/1024 according to the difference between the winner and the sub-optimal candidate; image drifting, block shape change or security baseline failure will be reassessed immediately. Candidate explores using a wide field worker to avoid and import all encoders at the same time.

<a id="62-compression-segmentchunk-内部为什么还要分段"></a>

### 6.2 Compression Segment：Chunk 内部为什么还要分段 / 6.2 Compression Segment: Why do you want to split it internally?

<a id="621-blockchunksegment-和-partition-的关系"></a>

#### 6.2.1 Block、Chunk、Segment 和 Partition 的关系 / 6.2.1 Relationship between Block, Chunk, Segment and Partition

代码中有几个容易混淆的“分段”概念，它们处在不同层级：

There are several confusing concepts of "sub-sections" in the code, which are at different levels:

```text
SSTable File
└── Block：归属于一个存储时间窗口的一组多通道数据
    └── ColumnChunk：Block 内某一个 Channel 的连续 typed samples
        └── Codec Segment：约固定时长的编码窗口
            └── Algorithm Partition/Frame：某些 codec 自己的独立解码单元
```

| 名称<br>Name | 决定参数<br>Decision parameters | 典型默认值<br>Typical Defaults | 主要目的<br>Main purpose |
| --- | --- | --- | --- |
| 自动分块<br>Adaptive blocks | `flush_auto_window_duration` / `import_auto_window_duration` | 实时默认关闭，EDF/BDF 导入默认开启。每 250 毫秒分析一次信号变化，按通道投票和预计大小提出分块方案，试压后含索引和模型的总字节数更少才切块。<br>Off by default for flushes and on for EDF/BDF import. Evaluate signal changes every 250 ms and propose cuts by channel votes and estimated size. Split only if trial encoding saves bytes including indexes and models. | 实时可启用自动分块并设置 `max_block_duration_ms: 30000`。1 秒上限不会产生多秒块。不会推迟刷盘。<br>For realtime use, enable adaptive block sizing and set `max_block_duration_ms: 30000`. A 1-second cap prevents longer blocks. Flush timing stays unchanged. |
| SSTable Block | `max_block_duration_ms` 或 `import_max_window_duration_ms`<br>`max_block_duration_ms` or `import_max_window_duration_ms` | 代码默认实时 1 秒、导入 10 秒<br>Code default in real time 1 second, import 10 seconds | 文件索引、按存储时间窗口定位、多通道对齐<br>File index, location by storage time window, multi-channel alignment |
| ColumnChunk | Block、通道采样率、索引连续性<br>Block, channel sampling rate, index continuity | 一个 Block 内每通道一个或多个 Chunk<br>One or more Chunk per channel in a Block | 保存通道类型、起点、样本数和最终 codec<br>Save channel type, starting point, sample number and final codec |
| Codec Segment | `segment_duration_sec × sample_rate` | 1 秒对应的样本数<br>Number of samples in 1 second | 限制局部统计范围，避免一个异常跳变影响整个 Chunk，并支持范围解码<br>Limit the range of local statistics to avoid an abnormal jump affecting the whole of Chunk and support the decodement of ranges |
| Rice Partition | codec 内固定值<br>Fixed value within codec | 256 样本<br>256 Samples | 独立选择 predictor 和 Rice 参数，独立解码<br>Independent selection of predictor and Rice parameters, independent decode |
| FLAC Frame | 使用 Codec Segment 的样本数<br>Number of samples using Codec Security | 约 1 秒，最少 16 样本<br>About 1 second, minimum 16 samples | FLAC 帧级预测和范围跳过<br>FLAC frame prediction and range skip |

Block 决定“从文件中读哪一块”，Segment/Partition 决定“进入 Chunk 后解码哪一小段”。例如，512 Hz 通道写入一个 10 秒 Block 时，Chunk 有 5120 个样本；默认 `segment_duration_sec=1` 时，Delta+BitPack 会在这个 Chunk 内形成 10 个 512 样本 Segment。

Block decides which piece to read from the file, Segment/Partition determines which fraction to decode after entering Chunk. For example, when 512 Hz channel is written in a 10-second Block, Chunk has 5120 samples; Delta+BitPack will form 10 512 samples within this Chunk by default `segment_duration_sec=1`.

<a id="622-segment-长度如何计算"></a>

#### 6.2.2 Segment 长度如何计算 / 6.2.2 How to calculate the length of Segment

统一计算位于 codec 的 `internal/codec/segment`：

Unified calculation of `internal/codec/segment` in codec:

```text
segmentSamples = round(sampleRate × segmentDurationSec)
```

规则如下：

The rules are as follows:

- 默认 `segmentDurationSec = 1.0`；<br>Default `segmentDurationSec = 1.0`;
- 已知采样率时四舍五入到整数样本，并保证至少 1 个样本；<br>(b) The sample is rounded to the integer and at least one sample is assured when the sampling rate is known;
- 采样率未知或小于等于 0 时使用 `FallbackSamples = 250`；<br>Use `FallbackSamples = 250` when the sampling rate is unknown or less than 0;
- EEGDB 打开数据库时调用 `SetSegmentDurationSec`；该值是进程全局配置，只初始化一次，同一进程随后打开的数据库必须使用相同值；<br>EEGDB calls `SetSegmentDurationSec` when opening a database; this value is the process ' s global configuration and only initializes once, and the database that is subsequently opened by the same process must use the same value;
- DWT/DCT 会再把计算结果向上取到 2 的幂，DWT 最少 8 点，DCT 最少 16 点；<br>DWT/DCT will take the calculation up to a 2-point calculator, DWT at least 8 points and DCT at least 16 points;
- FLAC 使用计算结果作为 block size，最少 16 点。<br>FLAC uses the calculation as block size with a minimum of 16.

常见换算示例：

Examples of common conversions:

| 采样率<br>Sample Rate | `segment_duration_sec` | Segment 样本数<br>Number of Segment samples | 近似时间跨度<br>Approximate time horizon |
| ---: | ---: | ---: | ---: |
| 250 Hz | 1.0 s | 250 | 1.0 s |
| 512 Hz | 1.0 s | 512 | 1.0 s |
| 1000 Hz | 0.5 s | 500 | 0.5 s |
| 未知<br>Unknown | 任意正值<br>Any positive value | 250 fallback | 无法从采样率精确换算<br>Could not be accurately converted from sample rate |

<a id="623-deltabitpack-的-edbs-分段格式"></a>

#### 6.2.3 Delta+BitPack 的 EDBS 分段格式 / 6.2.3 EDBS sub-format for Delta+BitPack

`int16` 和 `int24/int32` 的 Delta+BitPack 首先按上述样本数切段。Chunk 不超过一个 Segment 时直接保存单段裸 payload；只有超过 Segment 长度时才增加 `EDBS` 容器：

The Delta+BitPacks for `int16` and `int24/int32` start with the above-mentioned sample sections. CHUNK saves a single strip of nudity payload directly when it does not exceed one Segment; `EDBS` packagings are added only if they exceed Segment 's length:

```text
EDBS segmented payload
├── Magic                 4 B   "EDBS"
├── SegmentCount          u32
└── repeated SegmentCount times
    ├── NumSamples        u32
    └── DeltaBitPackBlob  variable
```

EDBS 不保存显式 offset 表。解码器从前向后读取每段 `NumSamples`，再从段内 bit width 推导 blob 长度，因此可以扫描并跳过与查询范围无交集的段，而不对这些段执行 Delta 还原。

EDBS does not save visible atfset tables. The decoding device used to read each paragraph `NumSamples` backwards, then extrapolate blob length from the bit width in the segment so it can scan and skip segments that do not intersect with the query range and do not execute Delta for these paragraphs.

每个 Segment 的 Delta+BitPack 都重新保存首值并重新计算 bit width：

Every Delta+BitPack of Segment saves the header and recalculates bit Width:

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

Encoding steps are:

1. 计算相邻样本差值 `delta[i] = sample[i] - sample[i-1]`；<br>Computation of the adjacent sample margin `delta[i] = sample[i] - sample[i-1]`;
2. 找到该 Segment 的最大绝对 delta；<br>Find the biggest absolute delta of this Segment;
3. 以“幅值位数 + 1 个符号位”得到统一 `BitWidth`；全零 delta 的 width 为 0；<br>Harmonized `BitWidth` with "Range bits + 1"; zero delta's width 0;
4. 将所有 delta 按二进制补码连续 bit-pack；<br>Keep all deltas by binary patches bit-pack;
5. 下一 Segment 重新从自己的 `FirstValue` 开始，不依赖上一段。<br>The next Segment starts again with its own `FirstValue`, without relying on the previous part.

独立重置有三个效果：

The independent reset has three effects:

- 一个运动伪迹、饱和跳变或电极瞬变只会抬高所在 Segment 的 bit width，不会放大整个 10 秒 Chunk；<br>A motion perjury, saturation jump or electrodes instantaneously lifts a bit Width of Segment and does not magnify the whole 10-second Chunk;
- 范围读取只需解压覆盖 `[start,end)` 的 Segment；<br>The range is read only by decompression over `[start,end)`.
- 任一 Segment 都有独立首值，解码不需要从 Chunk 第一个样本开始累计 delta。<br>Any Segment has a stand-alone lead value, and decode does not need to accumulate delta from the first Chunk sample.

代价是 EDBS 固定 8 B，加上每段 4 B 样本数，以及每段自己的 3 B（int16）或 5 B（int32）首值/width 头。Segment 太短会增加 header 比例和候选比较成本；太长则更容易被局部异常拉高 bit width，并扩大范围读取的最小解码量。

The cost is for EDBS to fix 8B, plus the number of 4B samples per segment, and each of its own 3B(int16) or 5B(int32) header/width. Segment is too short to increase the header ratio and candidate comparison costs; it is more likely that too long will be pushed up by local anomalies bit width and expand the minimum decoder to read in range.

<a id="624-segment-范围解码路径"></a>

#### 6.2.4 Segment 范围解码路径 / 6.2.4 Segment Range Decoding Path

查询先把绝对样本范围换算为 Chunk 内部的 `sampleStart/sampleEnd`，再进入 codec：

Query first converts the absolute sample range to `sampleStart/sampleEnd` inside Chunk, then enters codec:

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

If Delta+BitPack payload is packaged again by LZ4/Zstd, reading requires decompression of the entire secondary packaging and complete EDBS inner layer before it can be decoded selectively for Segment. Thus, Segment reduces Delta reconstruction and output distribution, but does not allow a single LZ4/Zstd payload to devolve from the middle directly.

<a id="625-其他-codec-如何使用分段"></a>

#### 6.2.5 其他 codec 如何使用分段 / 6.2.5 How other codec uses sub-paragraphs

| 编码器<br>Codec | 分段方式<br>Sub-paragraph approach | 是否受 `segment_duration_sec` 影响<br>Is it affected by `segment_duration_sec`? | 范围读取特点<br>Range Read Characteristics |
| --- | --- | --- | --- |
| Delta+BitPack | EDBS，按采样率换算<br>EDBS, converted by sampling rate | 是<br>Yes. | 跳过无关 Segment，只解相交段<br>Skip irrelevant Segment, only unintersect |
| DWT 有损<br>DWT Damage | 按时长换算后向上取 2 的幂，每段系数独立量化并单独 Zstd<br>Take 2 gills up after long conversion on time, with each coefficient independently quantified and separate Zstd | 是<br>Yes. | 当前解码入口重建完整 Chunk，再由上层截取范围<br>Current decoding entrance re-establish complete Chunk, then intercept range from the top |
| DCT 有损<br>DCT Damage | 按时长换算后向上取 2 的幂，每段独立保留高幅值系数并单独 Zstd<br>Take 2 gills up after long conversion on time, and keep each paragraph independently of the high-band coefficient and separate Zstd | 是<br>Yes. | 当前解码入口重建完整 Chunk，再由上层截取范围<br>Current decoding entrance re-establish complete Chunk, then intercept range from the top |
| 单/多通道 FLAC<br>Single/multi-channel FLAC | FLAC frame/block size 使用 Segment 样本数<br>FLAC sample/ block size using Segment | 是<br>Yes. | 逐 frame 扫描，跳过查询范围前的 frame<br>Scan by frame, skip before query |
| Predictive Rice | 固定 256 样本 Partition<br>Fixed 256 Sample Partition | 否<br>Yes | 每个 Partition 有首值、predictor、Rice `k` 和 byte length，只解相交 Partition<br>Each Part has first value, predictor, Rice `k` and byte ength, unintersect only |
| 多频道/大米<br>Multi-Channel/Graph Rice | 每通道或通道残差使用 Predictive Rice<br>Use Predictive Rice for each channel or passerby | 否<br>Yes | 只解目标区间所需的参考/父通道 Partition<br>Reference/Paternity only for target compartments |
| FrameBitPack | 整个 Chunk 一个 base + bit width<br>The whole Chunk base + bit width | 否<br>Yes | 可直接从目标 bit offset 读取范围<br>Read range directly from target bit input |
| Gorilla XOR、Simple8b、Event 字典<br>Gorilla XOR, Simple8b, Event Dictionary | 当前没有基于该全局 Segment 的外层切分<br>There is currently no exterior cut based on this global Segment | 否<br>Yes | 当前对应读取路径通常先解完整 Chunk<br>Current corresponding reading path usually solves the whole chunk |
| WavPack | 使用 WavPack 自己的块结构<br>Use WavPack's own block structure | 否<br>Yes | 由 WavPack range decoder 处理<br>Handled by WavPack Range decoder |

Predictive Rice 的 Partition 与 EDBS Segment 目标类似，但配置不同。每个 256 样本 Partition 会在 previous、linear、zero 三种 predictor 中选择残差 bit 成本最低者，再选择 Rice 参数 `k`；Partition Header 保存样本数、predictor、`k`、payload byte length 和首值，因此可以直接跳过不相交 Partition。

The Partition of Predictive Rice is similar to the EDBS Segment objectives, but different configurations. Each 256 samplePartition selects the least cost of the difference bit in previous, linear, Zero three predictors, then the Rice parameter `k`; Part Header saves samples, preredictor, `k`, Payload byte length, and therefore skips the non-transactional part.

<a id="626-segment-与二级压缩best-策略的关系"></a>

#### 6.2.6 Segment 与二级压缩、Smallest 策略的关系 / 6.2.6 Relationship of Segment to Secondary Compression, Smallest Policy

Segment 是信号编码的一部分，候选选择在它之后进行：

Segment is part of the signal code, and the candidate goes after it:

```text
int16/int24 samples
  -> 按 Segment 生成 EDBS Delta+BitPack 候选
  -> 可选将整个 EDBS payload 包装为 LZ4 或 Zstd
  -> 同时尝试 Predictive Rice / FLAC / WavPack 等候选
  -> 按完整 payload 字节数选择最小者
```

所以 `CompressAlgo=DeltaBitPack` 表示 Chunk 保存 EDBS 或短窗口使用的单段裸 Delta blob；`CompressAlgo=LZ4/Zstd` 在整数 PCM 路径表示内层仍是 EDBS/Delta+BitPack。最终如果 Smallest 选择了 Rice、FLAC、WavPack 或跨通道 Bundle，EDBS 候选不会写入文件，但 `segment_duration_sec` 仍可能影响 FLAC frame 大小。

Thus `CompressAlgo=DeltaBitPack` means that the Chunk saves EDBS or a single raw Delta blob for short windows; `CompressAlgo=LZ4/Zstd` indicates in an integer PCM path that the inner layer is still EDBS/ Delta+BitPack. Ultimately, if Smallest selects Rice, FLAC, WavPack or Cross-channel Bundle, EDBS does not write files but `segment_duration_sec` may still affect the size of FLAC Africa.

<a id="63-跨通道-bundle"></a>

### 6.3 跨通道 Bundle / 6.3 Cross-channel Bundle

同一个 Block 中至少两个 Chunk 同时满足以下条件时，可尝试 bundle：

If at least two of the same Block Chunk fulfils the following conditions, you can try a bundle:

- 都是 `int16` 或 `int24`，且类型相同；<br>Both `int16` or `int24`, and of the same type;
- 样本数、`StartIndex` 和采样率相同；<br>The number of samples, `StartIndex` and the sampling rate are the same;
- 未启用有损编码；<br>Failure to enable impairment codes;
- Block codec 为 `smallest` 或 `flac`。<br>Block codec is `smallest` or `flac`.

Writer 会比较独立 Chunk 总大小与候选 bundle 总大小：

Writer compares the total size of Chunk with the total size of the candidate bookle:

- 多渠道法律援助;<br>Multi-Channel FLAC；
- Graph Rice，即自适应选择父通道后编码残差（`smallest`）。<br>Multi-Channel Predictive Rice（`smallest`）；

只有 bundle 加上每通道引用描述仍然更小时才采用。每个 Chunk 保留自己的 Channel Header，但数据区改为指向共享 Bundle Payload，因此仍能按单通道范围读取。

Only the bundle plus each channel reference description is used more hourly. Each chunk retains its own Channel Header, but the data area is changed to share Bundle Payload and thus can still be read in a single-channel range.

<a id="64-可选有损压缩"></a>

### 6.4 可选有损压缩 / 6.4 Optimal impairment compression

`import_lossy_codec` 可配置：

`import_lossy_codec` can be configured:

- `dwt`：Haar DWT、阈值和量化，适用于 `int16/int24`；<br>`dwt`: Haar DWT, threshold and quantification, applicable to `int16/int24`;
- `dct`：DCT-II 后保留部分系数，适用于 `int16/int24`；<br>`dct`: partially retained after DCT-II, applicable to `int16/int24`;
- `uv1`、`uv0.1`、`uv0.01`、`uv0.001`：把指定值作为 µV 量化精度，自动以其一半作为最大绝对误差，确定居中偏移、量化步长和 INT16/INT24 表示，支持 `float32` 与 `float64`。<br>`uv1`, `uv0.1`, `uv0.01`, `uv0.001`: Use the specified value as a μV quantitative accuracy, automatically using half of it as the maximum absolute error, determine middle deviation, quantify step length and INT16/INT24 indicate support for `float32` and `float64`.

启用有损模式会关闭跨通道 bundle。UV 量化只接受 `FLOAT32/FLOAT64` 导联；整数 ADC 导联不能使用 UV 模式。默认是 `none`，即全链路无损。

Enables damage mode to close cross-channel bundle. The UV quantification accepts only `FLOAT32/FLOAT64`; the integer ADC link cannot use UV mode. Default is `none`, which means that the whole chain is intact.

未启用有损模式时，Smallest 仍会优先尝试无损浮点整数化。只有当 `ScaleFactor/Offset` 映射对本 Chunk 的每个样本都能逐位还原且整数载荷小于原始浮点载荷时才采用；否则自动回退 Gorilla/raw，不改变数据精度。

Smallest will still try no-loss integer if the impaired mode is not enabled. Only when `ScaleFactor/Offset` maps each sample of this Chunk can be reset by place and the whole load is smaller than the original floating point payload; otherwise, it will return to Gorilla/raw without changing data accuracy.

<a id="7-lsm-各层如何存储"></a>

## 7. LSM 各层如何存储 / 7. How the LSM layers are stored

| 层级<br>Level | 产生方式<br>Method of generation | 物理位置与格式<br>Physical Location and Formatting | 文件组织<br>Documentation | 压缩策略<br>Compression Policy | 生命周期<br>Life cycle |
| --- | --- | --- | --- | --- | --- |
| WAL | 实时写入先行追加<br>Add before writing in real time | `<data_dir>/wal/<study_id>/*.wal` | 单点记录或带 CRC 的批量帧<br>Scalar records or checksummed batch frames | 不压缩<br>Do Not Compress | SSTable 发布、MemTable 清空后 Checkpoint 并清理<br>Checkpoint after release of STtable, emptying of MemTable |
| MemTable | WAL 成功后写入<br>WAL write after success | 进程内存，按 Study 独立<br>Process memory, press Study independent | 默认 1 active + 1 immutable；每表为 `channel_id -> records/typed batch skip list`<br>Default 1 action + 1 immutable; `channel_id -> records/typed batch skip list` for each table | 不压缩<br>Do Not Compress | active 达容量后切换，immutable 后台 Flush；槽位耗尽时写入背压<br>Active toggle, immutable backstage Flush; write back pressure when slots run out |
| L0 | MemTable Flush；EDF/BDF 直接导入<br>MemTable Flush;EDF/BDF Direct Import | `<data_dir>/sstables/*.edb` | 可有多个时间范围相邻或重叠的不可变文件<br>There may be multiple non-variable documents with multiple time frames adjacent or overlapping | Flush/导入配置的 codec；可 bundle/有损<br>Flush/import configuration codec;can bookle/depreciation | 同一 Study 至少 2 个活动 L0 时可合并到 L1<br>The same Study at least 2 activities L0 can be merged to L1 |
| L1 | 合并至少 2 个活动 L0<br>Merge at least 2 activities L0 | `<data_dir>/sstables/<study>_L1_*.edb` | 读取源文件，按通道合并、重新分块并写成单文件<br>Read source files, merge and split into one file by channel | `compact_block_codec`，默认 Zstd；compaction 不延续有损模式，但源数据若已是有损则无法恢复精度<br>`compact_block_codec`, default Zstd;compation does not continue damage mode, but source data cannot recover accuracy if damaged | 至少 2 个活动 L1 时可合并到 L2<br>At least 2 activities L1 can be merged to L2 |
| L2 | 合并至少 2 个活动 L1<br>Merge at least 2 activities L1 | `<data_dir>/sstables/<study>_L2_*.edb` | 当前最高稳定层，格式与其他层相同<br>Current highest level of stability, same format as other layers | 同 L1，重新编码<br>L1, recode | 当前没有 L2→L3 compaction；可进入冷存储<br>No L2<unk>L3 command; access to cold storage |
| 冷副本<br>Cold Copy | 新 compaction 输出达到 offload level<br>New command output reaches offload level | local 目录或 S3 兼容对象，key 为 `<study_id>/<filename>`<br>Local directory or S3 compatible object, key is `<study_id>/<filename>` | 保存完整 `.edb` 对象，SQLite 记录 `RemoteKey`<br>Save complete `.edb` object, SQLite record `RemoteKey` | 不再次压缩<br>Do Not Compress Again | 本地缺失时下载到 SSTable/cache 路径后读取<br>Download to STtable/cache path after reading when local is missing |

### 7.1 L0

L0 是所有新 SSTable 的入口层：实时 Flush 明确写 `Level=0`；EDF/BDF 初次导入的引用默认也是 0。多个 L0 允许索引范围重叠，查询时按起始索引排序并用高水位去重。

L0 is the entrance level for all new SSTables: Frush in real time clearly writes `Level=0`, and EDF/BDF defaults for initial import are 0. Multiple L0 allow index ranges to overlap, sorting by starting index and weighting with a high water level when searching.

### 7.2 L1

当一个 Study 有至少两个未 tombstone 的本地 L0 文件时，compaction 会：

When a Study has at least two local L0 files without tombstone, action will:

1. 按 `CreatedAt`、`IndexRange.Start` 排序源文件；<br>Sort source files by `CreatedAt`, `IndexRange.Start`;
2. 对每个通道读取 `[minIndex, maxIndex)`；<br>Read `[minIndex, maxIndex)` for each channel;
3. 用高水位跳过重叠部分；<br>(b) High water levels are used to jump over overlapping parts;
4. 根据通道采样率重新切块；<br>Resection based on the sampling rate of the channel;
5. 用 compaction codec 写一个新的 L1 文件。<br>Write a new L1 file with company codec.

当前 compaction 的通道合并分支覆盖 `int16`、`int24`、`float32`、`float64` 和 `int64`。合并时保留每个 Chunk 的真实 `StartIndex`，按新文件/新批次覆盖旧值，并把带缺口的数据重新组织为多个连续 Span。

The current channel merge branch covers `int16`, `int24`, `float32`, `float64` and `int64`. The combination maintains the real `StartIndex` for each Chunk, covering old values by new file/ batch, and reorganizes data with gaps into multiple continuous Span.

新文件完整落盘后，在一个 SQLite 事务中发布 L1、把所有输入引用标记为 tombstone，并加入 `pending_gc`。随后尽力在旧 `.edb` File Header 上写 tombstone 标记；达到 GC 宽限期后才物理删除。

Once the new file is fully undone, L1 will be published in a SQLite service, all input references will be marked tombstone and added to `pending_gc`. Every effort will then be made to write tombstone tags on the old `.edb` File Header; physical deletion will not take place until the GC grace period has been reached.

<a id="73-l2-和冷存储"></a>

### 7.3 L2 和冷存储 / 7.3 L2 and cold storage

同一次 `CompactStudy` 会先尝试 L0→L1，再尝试 L1→L2。当至少有两个活动 L1 时生成一个 L2。当前实现到 L2 为止，没有更高层的按大小或文件数分级策略。

Same one. `CompactStudy` L0<unk>L1, then L1<unk>L2. Generates an L2 when at least two activities L1 are in L2. There is no higher-level scalding policy until L2.

启用冷存储且新文件 Level 达到 `offload_level`（默认 2）时，compaction 在提交元数据前先把 `.edb` 上传/复制到 local 或 S3 后端并写入 `RemoteKey`。当前实现不会在上传成功后立即删除本地热副本；“远端拉回”仅在本地文件已经不存在时发生。

Enables cold storage and new file Level to `offload_level` (default 2), command uploading/ copying `.edb` to local or S3 backend and writing to `RemoteKey` before submitting metadata. Current realization does not remove local thermal copy immediately after upload success; " Remote Pullback" only occurs when local files are no longer available.

<a id="8-客户端文件上传"></a>

## 8. 客户端文件上传 / 8. Upload of client files

EDF/BDF 等源文件由 Python client 解析。客户端通过 TCP 创建 Study、按时间顺序上传各通道样本和事件，最后触发 Flush。服务端写入按 WAL、MemTable、L0 SSTable 路径执行，接收客户端解析后的数据。`eegdb-storage` 独立库提供本地文件导入 API。

Source files such as EDF/ BDF are sorted by Python client. The client creates Study through TCP, uploads each channel samples and events in chronological order, and finally triggers Flush. The service writes on the WAL, Memtable, L0 SSTable path without providing an original EDF/BDF file import interface. `eegdb-storage` maintains its local file to import API.

<a id="9-崩溃一致性与删除语义"></a>

## 9. 崩溃一致性与删除语义 / 9. Consistency of collapse and removal of semantics

关键顺序是：

Key sequences are:

```text
WAL append
  -> MemTable mutation
  -> complete and fsync new SSTable
  -> publish SSTableRef in SQLite transaction
  -> clear MemTable
  -> WAL checkpoint
```

这使以下恢复路径成立：

This has led to the establishment of the following path for recovery:

- SSTable 未完成：SQLite 不可见，WAL 回放；<br>SSTable not completed: SQLite invisible, WAL playback;
- SSTable 完成但未发布：WAL 仍可回放，孤儿文件可由检查工具发现；<br>SSTable completed but not released: WAL can still be replayed and orphan documentation found by means of a check-up tool;
- SSTable 已发布但 WAL 未 checkpoint：可能回放出重叠热数据，读取/compaction 使用索引高水位去重；<br>SSTable has been released but WAL does not check point: it is possible to release overlapping heat data and read/compaction uses indexed high water levels for weighting;
- compaction 新文件未提交：旧文件仍是活动引用；<br>No new document has been submitted: the old document is still an active reference;
- compaction 已提交：新文件可见，旧引用 tombstone 并延迟 GC。<br>Commaction has been submitted: a new document can be found, old reference tombstone and delay GC.

SSTable 是不可变文件。更新不是原地修改样本，而是生成新文件并通过 SQLite 事务切换引用；唯一的原地 Header 修改是为废弃文件设置 tombstone 标志并重算 Header CRC。

SSTable is a non-variable file. The update does not modify the sample in situ, but generates new files and switch references through SQLite; the only change in place is to set the tombstone logo for the abandoned document and recalculate Header CRC.

<a id="10-当前实现中的配置注意点"></a>

## 10. 当前实现中的配置注意点 / 10. Current realized configuration focus points

配置层定义了三类 codec：

The configuration layer defines three types of codec:

```yaml
storage:
  memtable_size: 67108864
  memtable_count: 2
  flush_block_codec: lz4
  import_block_codec: best
  compact_block_codec: zstd
```

`db.Open` 构造 MemTableManager 时传入 `WindowDurationMs` 和 `FlushBlockCodec`；EDF/BDF 导入独立使用 `ImportWindowDurationMs`、`ImportBlockCodec` 和导入有损配置。实时 TCP Flush 默认保持无损，不会继承文件导入的有损设置。

`db.Open` constructs the MemTableManager enter `WindowDurationMs` and `FlushBlockCodec`; EDF/BDF import independently using `ImportWindowDurationMs`, `ImportBlockCodec` and import damage configuration. Real-time TCP Flush default remains intact and does not inherit damaging settings for file import.

`memtable_count` 统计 active 和 immutable 的总数，默认值 2 与常见 LSM 的双 write-buffer 配置一致。增加数量可以吸收更长的 flush 尾延迟，但每个 Study 的内存上限也会近似按 `memtable_size * memtable_count` 增长。

The `memtable_count` statistical activity and immutable total, default value 2 corresponds to the common LSM double write-buffer configuration. Increases can absorb longer flush tail delays, but each Study memory cap will also grow by `memtable_size * memtable_count`.

WAL 每次写入或批量写入完成后会 flush 并同步文件；当前 segment 达到 64 MiB 后关闭并轮转到下一个编号文件。MemTable checkpoint 只删除最大 Sequence 已完全被发布 SSTable 覆盖的 WAL 文件。

The WAL closes and rotates to the next numbered file after each writing or batch has been completed; the current segment reaches 64 MiB. Only removes maximum Sequence from a WAL file that is fully covered by SSTable.

<a id="11-代码索引"></a>

## 11. 代码索引 / 11. Code index

| 主题<br>Theme | 实现位置<br>Realize Location |
| --- | --- |
| 实时写入口<br>Writing Port in Real Time | `eegdb-storage/internal/db/signal_write.go` |
| WAL 和恢复<br>WAL and Recovery | `eegdb-storage/internal/engine/wal.go`、`eegdb-storage/internal/engine/wal_batch.go`、`eegdb-storage/internal/db/recovery.go` |
| MemTable 和 Flush<br>MemTable and Flush | `eegdb-storage/internal/engine/memtable.go`、`eegdb-storage/internal/db/flush.go` |
| SSTable 布局与写入<br>STtable Layout and Writing | `eegdb-storage/internal/sstable/layout.go`、`eegdb-storage/internal/sstable/writer.go` |
| Chunk 与 Bundle 压缩<br>Chunk and Bundle compression | `eegdb-storage/internal/sstable/chunk_codec.go`、`eegdb-storage/internal/sstable/bundle.go` |
| Segment 配置与 EDBS<br>Segment Configuration and EDBS | `../eegdb-codec/internal/codec/segment/`、`../eegdb-codec/internal/codec/signal/deltabp/segmented.go` |
| Rice Partition | `../eegdb-codec/internal/codec/signal/rice/rice.go` |
| 分层合并<br>Layer Merge | `eegdb-storage/internal/engine/compaction/compact.go`、`eegdb-storage/internal/db/compaction.go` |
| 元数据原子发布<br>Metadata Atom Release | `eegdb-storage/internal/meta/storage.go`、`eegdb-storage/internal/meta/schema.go` |
| 冷存储<br>Cold storage | `eegdb-storage/internal/db/db_cold.go`、`eegdb-storage/internal/coldstorage/` |
