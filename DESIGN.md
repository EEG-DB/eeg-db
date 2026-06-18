# EEGDB 架构设计文档

> 一个面向 EEG（脑电图）数据的专用时序数据库
> 
> 存储引擎参考 InfluxDB TSM，SSTable 采用 EDF 强时间对齐语义，Go 语言实现。

---

## 目录

- [1. 设计哲学](#1-设计哲学)
- [2. 核心概念映射](#2-核心概念映射)
- [3. 数据模型](#3-数据模型)
  - [3.1 Study（核心实体）](#31-study核心实体)
  - [3.2 通道定义](#32-通道定义)
  - [3.3 数据类型](#33-数据类型)
- [4. 存储引擎架构](#4-存储引擎架构)
  - [4.1 整体架构](#41-整体架构)
  - [4.2 写入路径](#42-写入路径)
  - [4.3 读取路径](#43-读取路径)
- [5. SSTable 二进制布局](#5-sstable-二进制布局)
  - [5.1 文件整体结构](#51-文件整体结构)
  - [5.2 File Header](#52-file-header)
  - [5.3 Channel Directory](#53-channel-directory)
  - [5.4 Data Block](#54-data-block)
  - [5.5 Event Block](#55-event-block)
  - [5.6 索引区](#56-索引区)
  - [5.7 File Footer](#57-file-footer)
  - [5.8 格式版本兼容策略](#58-格式版本兼容策略)
- [6. 压缩策略](#6-压缩策略)
  - [6.4 跨通道 FLAC Bundle（方案）](#64-跨通道-flac-bundle方案)
- [7. 索引系统](#7-索引系统)
  - [7.1 Study 属性倒排索引](#71-study-属性倒排索引)
  - [7.2 SSTable 内部索引](#72-sstable-内部索引)
- [8. 数据导入](#8-数据导入)
- [9. 查询引擎](#9-查询引擎)
  - [9.1 查询类型](#91-查询类型)
  - [9.2 查询执行流程](#92-查询执行流程)
  - [9.3 查询资源治理（生产必需）](#93-查询资源治理生产必需)
- [10. AI 与大数据接口](#10-ai-与大数据接口)
- [11. 分布式架构（远期）](#11-分布式架构远期)
- [12. 模块划分](#12-模块划分)
- [13. 功能优先级与路线图](#13-功能优先级与路线图)
- [14. 与 InfluxDB / EDF 的对比](#14-与-influxdb--edf-的对比)

---

## 1. 设计哲学

### 1.1 为什么要造这个轮子

现有方案的痛点：

| 维度 | 通用 TSDB（InfluxDB） | 文件存储（EDF） | EEGDB 定位 |
|------|----------------------|----------------|-----------|
| 写入模型 | 点写入，无采样率约束 | 批量文件，无实时流 | **流式+批量混合** |
| 时间对齐 | 弱（任意时间戳） | 极强（固定记录时长） | **强时间对齐+任意精度** |
| 通道语义 | 无（纯 tag） | 内嵌（label/物理单位） | **原生通道模型** |
| 数据类型 | float/int 为主 | 16-bit int ADC | **ADC 原始值+物理值+事件** |
| 压缩效率 | 通用算法 | 无压缩 | **感知压缩（利用 EEG 特性）** |
| AI 友好性 | 需导出转换 | 需加载全文件 | **原生 Chunk/Tensor 接口** |

### 1.2 核心设计原则

1. **Study 为核心实体**：一次采集就是一个 Study，带可检索属性。
2. **强时间对齐**：Block 按固定时间窗口切分（致敬 EDF Data Record），内部列式存储。
3. **隐式时间戳优先**：固定采样率场景下不逐点存时间戳，通过起始时间+索引推导；异常采样再显式编码。
4. **列式存储**：每个通道的数据在 Block 内连续存放，便于压缩和按通道查询。
5. **原子发布**：导入、Flush、Compaction 均采用“先写临时文件，后元数据提交”的原子发布流程。
6. **零拷贝 AI 读取**：解压后数据直接映射为 Apache Arrow RecordBatch。
7. **可演进格式**：磁盘格式版本化，可前向/后向兼容。

---

## 2. 核心概念映射

```
InfluxDB              EEGDB
─────────────────────────────────────────────────
Database      →       Database（一个实验室实例）
Measurement   →       Study（一次采集/记录单元）
Tags          →       Study Attributes（属性标签）
Series        →       Study（StudyID 即 series key）
Fields        →       Channels（通道数据）
Points        →       Samples（采样点）
Shard         →       Shard（按时间分片）
```

**Study 的本质**：一个带属性的采集实体，是检索和数据挂载的入口。一个 Study 的数据按时间分片到多个 SSTable 文件。

---

## 3. 数据模型

### 3.1 Study（核心实体）

```go
type Study struct {
    // 核心标识
    StudyID   string    // 全局唯一，服务端 Snowflake 数字 ID（字符串形式）
    Name      string    // 人类可读名称
    CreatedAt time.Time
    
    // 属性标签（可检索，类比 InfluxDB tags）
    Attributes StudyAttrs
    
    // 时间范围
    StartTime time.Time
    EndTime   time.Time
    Duration  int64     // 毫秒
    
    // 受试者信息
    SubjectID string
    PatientID string
    
    // 通道定义
    Channels []ChannelDef
    
    // 物理存储（按时间分片的 SSTable 文件列表）
    SSTableFiles []SSTableRef
    
    // 统计缓存
    Stats StudyStats
}

type StudyAttrs struct {
    Lab                string            // 实验室
    PrincipalInvestigator string         // 负责人
    DeviceType         string            // 设备型号
    DeviceSerial       string            // 设备序列号
    SamplingRate       string            // 采样率
    Paradigm           string            // 实验范式
    Population         string            // 人群
    Condition          string            // 实验条件
    Session            string            // 访次
    EthicsApproval     string            // 伦理批号
    Custom             map[string]string // 自定义属性
}

type SSTableRef struct {
    FilePath    string    // 相对路径
    ShardID     string    // 所属分片
    TimeRange             // 文件覆盖的时间范围
    NumBlocks   int       // Block 数量
    DataSize    int64     // 文件大小
}
```

### 3.2 通道定义

每个通道固定 **256 字节**（与 EDF 信号头部兼容）：

```go
type ChannelDef struct {
    Label        string  // 通道标签，如 "EEG F3-C3"
    Type         string  // 信号类型：EEG, ECG, EMG, EOG, TRIGGER
    Unit         string  // 物理单位：uV, mV
    ChannelID    uint16  // 通道唯一 ID
    DataType     uint8   // 0x01=INT16, 0x02=INT24, 0x03=FLOAT32, 0x04=FLOAT64, 0x05=INT64, 0xFF=EVENT
    SampleRate   float64 // Hz
    PhysicalMin  float64
    PhysicalMax  float64
    DigitalMin   int32
    DigitalMax   int32
    ScaleFactor  float64 // 物理↔数字转换系数
    Offset       float64
    Transducer   string  // 传感器描述
    Prefilter    string  // 滤波器描述
}
```

### 3.3 数据类型

| 类型编码 | 名称 | 用途 | 压缩策略 |
|---------|------|------|---------|
| 0x01 | ADC_RAW_INT16 | 原始采样值（最常见） | Delta + Bit-Pack |
| 0x02 | ADC_RAW_INT24 | 高精度设备原始值 | Delta + Bit-Pack |
| 0x03 | FLOAT32 | 校准后的物理值 | Gorilla XOR |
| 0x04 | FLOAT64 | 高精度物理值 | Gorilla XOR |
| 0x05 | INT64 | 派生指标（HR, band power） | Delta + Simple8b |
| 0xFF | EVENT | 事件标签（onset/duration/code） | 独立存储，RLE + Dict |

---

## 4. 存储引擎架构

### 4.1 整体架构

```
┌─────────────────────────────────────────────────────────────┐
│  Layer 3: Study Catalog                                      │
│  ├── Study 定义 + Attributes                                 │
│  ├── 属性倒排索引（Attribute → [StudyIDs]）                   │
│  └── Study → SSTable 文件映射                                │
├─────────────────────────────────────────────────────────────┤
│  Layer 2: SSTable Storage（TSM-like）                        │
│  ├── WAL → MemTable → Immutable → SSTable Flush             │
│  ├── SSTable 文件（Header + Blocks + Index + Footer）        │
│  ├── Compaction（L0→L1→L2）                                  │
│  └── Block Index / Channel Index / Bloom Filter              │
├─────────────────────────────────────────────────────────────┤
│  Layer 1: Ingest & Query                                     │
│  ├── 实时流式写入（TCP/HTTP/gRPC）                            │
│  ├── EDF/FIF/CDT 批量导入                                    │
│  └── 查询引擎（属性过滤 → SSTable 读取 → 合并）                │
└─────────────────────────────────────────────────────────────┘
```

### 4.2 写入路径

#### 实时流式写入

```
EEG 放大器 → TCP/UDP/gRPC 流 → 采集服务
                                    │
                                    ▼
                           ┌─────────────────┐
                           │  环形缓冲区      │  ← 抗抖动，对齐多通道（10-100ms 窗口）
                           │ (per Study)     │
                           └────────┬────────┘
                                    │
                           ┌────────▼────────┐
                           │   MemTable      │  ← 按通道分片的跳表/红黑树
                           │  (Channel×Time) │
                           └────────┬────────┘
                                    │ 达到阈值（如 64MB）
                           ┌────────▼────────┐
                           │ Immutable Table │  ← 后台刷盘为 SSTable
                           └─────────────────┘
```

#### 批量文件导入

导入路径不经过实时写入 MemTable/WAL 队列，而是走 **批处理原子发布流程**：

1. 解析源文件并写入 `*.tmp.edb`
2. 对临时文件执行校验与 `fsync`
3. 在元数据事务内写入 `SSTableRef`
4. `rename(tmp -> final)` 原子发布
5. 提交事务并异步清理残留临时文件

> 任一步骤失败都不会发布半成品文件；重试以 `import_job_id` 幂等去重。

| 格式 | 策略 | 说明 |
|------|------|------|
| **EDF** | 解析 Header → 按 Block 映射为 SSTable | 无需转换，直接生成内部格式 |
| **EDF+** | TAL 注释解析为 Event Block | 保留事件数据 |
| **FIF** | 调用 MNE C 库或纯 Go 解析 Tag 树 | 大文件分片并行导入 |
| **CDT** | 依赖官方 SDK 或中间转换 | 格式闭源，兼容性风险 |

### 4.3 读取路径

```
用户查询
    │
    ▼
Study Index（属性过滤）→ [StudyIDs]
    │
    ▼
Study Meta → [SSTableRef]（时间范围过滤）
    │
    ▼
SSTable Reader（mmap）
    ├── Block Index 二分查找 → 目标 Block
    ├── Channel Index 定位 → 目标 ColumnChunk
    ├── 解压（Delta/BitPack/Gorilla + LZ4/Zstd）
    └── 合并结果
    │
    ▼
Arrow RecordBatch / NumPy ndarray / 原始字节
```

---

## 5. SSTable 二进制布局

### 5.1 文件整体结构

```
┌──────────────────────────────────────────────────────────────────────────────┐
│                              EEG-SSTable (.edb)                              │
├─────────────────────┬────────────────────────────────────────────────────────┤
│ ① File Header       │ 固定 64 字节，文件级元信息                               │
├─────────────────────┼────────────────────────────────────────────────────────┤
│ ② Channel Directory │ [ChannelDef × N]，每个通道 256 字节                      │
├─────────────────────┼────────────────────────────────────────────────────────┤
│ ③ Data Blocks       │ [Block × M]，每个 Block = 固定时间窗口的列式数据         │
├─────────────────────┼────────────────────────────────────────────────────────┤
│ ④ Event Blocks      │ [EventBlock × K]，事件数据独立存放                     │
├─────────────────────┼────────────────────────────────────────────────────────┤
│ ⑤ Block Index       │ [BlockIndexEntry × M]，Block 级索引                    │
├─────────────────────┼────────────────────────────────────────────────────────┤
│ ⑥ Channel Index     │ [ChannelIndexEntry × N]（48B/条），通道级索引            │
├─────────────────────┼────────────────────────────────────────────────────────┤
│ ⑦ Event Index       │ [EventIndexEntry × K]，事件索引                        │
├─────────────────────┼────────────────────────────────────────────────────────┤
│ ⑧ Bloom Filters     │ 每个通道的 BloomFilter 位图                            │
├─────────────────────┼────────────────────────────────────────────────────────┤
│ ⑨ File Footer       │ 固定 32 字节，记录各索引区偏移量                        │
└─────────────────────┴────────────────────────────────────────────────────────┘
```

> **字节序**：全部 Little Endian
> **对齐**：所有结构按 8 字节对齐

### 5.2 File Header

固定 **64 字节**：

| Offset | Size | Field | Description |
|--------|------|-------|-------------|
| 0 | 4 | Magic | `"EEGS"` = `0x53 0x47 0x45 0x45` |
| 4 | 1 | Version | 当前版本 = `0x01` |
| 5 | 1 | Flags | 标志位（见下） |
| 6 | 2 | Reserved | 保留，填 0 |
| 8 | 8 | MinTime | 本文件数据起始时间（μs 精度 UTC） |
| 16 | 8 | MaxTime | 本文件数据结束时间（μs 精度 UTC） |
| 24 | 2 | NumChannels | 通道总数 |
| 26 | 2 | Reserved2 | 保留，填 0 |
| 28 | 4 | NumBlocks | 数据 Block 数量 |
| 32 | 4 | NumEventBlocks | 事件 Block 数量 |
| 36 | 4 | BlockDurationMs | 每个 Block 的时间窗口（ms），默认 1000 |
| 40 | 8 | ChannelDirOffset | ChannelDirectory 在文件中的偏移 |
| 48 | 8 | DataBlocksOffset | 第一个 Data Block 的偏移 |
| 56 | 4 | HeaderCRC32 | 前 56 字节的 CRC32（IEEE） |
| 60 | 4 | Reserved3 | 保留，填 0 |

**Flags 位定义**（仅文件语义，不承载压缩算法选择）：

| Bit | 含义 |
|-----|------|
| 0 | 是否包含事件数据 |
| 1 | 是否包含显式时间戳块 |
| 2 | 是否包含扩展元数据区 |
| 3 | 是否为 L0 层文件（未合并） |
| 4 | 逻辑删除（tombstone）；Reader 拒绝打开，后台 GC 到期后物理删除 |
| 5-7 | 保留 |

### 5.3 Channel Directory

每个通道固定 **256 字节**，与 EDF 信号头部兼容：

| Offset | Size | Field | Description |
|--------|------|-------|-------------|
| 0 | 16 | Label | 通道标签，如 `"EEG F3-C3"` |
| 16 | 16 | Type | 信号类型，如 `"EEG"`, `"ECG"` |
| 32 | 8 | Unit | 物理单位，如 `"uV"`, `"mV"` |
| 40 | 2 | ChannelID | 通道唯一 ID（uint16） |
| 42 | 1 | DataType | 数据类型编码 |
| 43 | 1 | Reserved | 保留 |
| 44 | 4 | Reserved2 | 对齐保留 |
| 48 | 8 | SampleRate | 采样率（Hz），float64 |
| 56 | 8 | PhysicalMin | 物理最小值（float64） |
| 64 | 8 | PhysicalMax | 物理最大值（float64） |
| 72 | 4 | DigitalMin | 数字最小值（int32） |
| 76 | 4 | DigitalMax | 数字最大值（int32） |
| 80 | 8 | ScaleFactor | 转换系数（float64） |
| 88 | 8 | Offset | 转换偏移（float64） |
| 96 | 80 | Transducer | 传感器描述 |
| 176 | 80 | Prefilter | 滤波器描述 |

### 5.4 Data Block

每个 Block 覆盖固定时间窗口（如 1 秒），内部按通道分 **Column Chunk**（列式存储）：

```
┌─────────────────────────────────────────────────────────────────┐
│                      Data Block Layout                           │
├─────────────────────┬───────────────────────────────────────────┤
│ Block Header        │ 固定 32 字节                               │
├─────────────────────┼───────────────────────────────────────────┤
│ Chunk Bitmap        │ 变长（由 ChunkBitmapBytes 指定）            │
├─────────────────────┼───────────────────────────────────────────┤
│ Column Chunk 0      │ [ChunkHeader(24B) + CompressedData]       │
│ Column Chunk 1      │ [ChunkHeader(24B) + CompressedData]       │
│ ...                 │ ...                                       │
├─────────────────────┼───────────────────────────────────────────┤
│ Block Footer        │ 4 bytes CRC32 + 4 bytes Padding           │
└─────────────────────┴───────────────────────────────────────────┘
```

#### Block Header（32 字节）

| Offset | Size | Field | Description |
|--------|------|-------|-------------|
| 0 | 8 | BlockStartTime | Block 起始时间（μs UTC） |
| 8 | 4 | BlockDurationMs | Block 时长（ms） |
| 12 | 4 | NumChunks | 本 Block 包含的 Column Chunk 数 |
| 16 | 2 | ChunkBitmapBytes | 通道存在位图字节长度（按通道数动态变化） |
| 18 | 2 | Reserved | 保留 |
| 20 | 4 | BlockDataSize | Block 数据部分总大小（含位图与所有 Chunk） |
| 24 | 4 | BlockCRC32 | Block Header + Bitmap + 所有 Chunk 的 CRC32 |
| 28 | 4 | Reserved2 | 保留 |

> Block Header 之后紧跟变长 `ChunkBitmap`，其长度由 `ChunkBitmapBytes` 指定。  
> 支持 64/128/256+ 通道，不再限制为 64 通道。

#### Column Chunk Header（24 字节）

| Offset | Size | Field | Description |
|--------|------|-------|-------------|
| 0 | 2 | ChannelID | 通道 ID |
| 2 | 1 | DataType | 数据类型 |
| 3 | 1 | CompressAlgo | 压缩算法编码 |
| 4 | 4 | NumSamples | 采样点数 |
| 8 | 4 | CompressedSize | 压缩后总大小 |
| 12 | 4 | UncompressedSize | 解压后大小 |
| 16 | 4 | SampleStartOffset | 相对 Block 起始样本偏移（用于 gaps/多采样率） |
| 20 | 2 | TimestampEncoding | 时间戳编码：0=隐式，1=Delta-Us |
| 22 | 2 | ChunkCRC16 | Chunk Header + Data 的 CRC16 |

**CompressAlgo 编码**：

| 编码 | 算法 |
|------|------|
| 0x00 | 无压缩 |
| 0x01 | Delta + BitPack |
| 0x02 | Delta-of-Delta + Simple8b |
| 0x03 | Gorilla XOR（float） |
| 0x04 | RLE |
| 0x05 | Frame-of-Reference BitPack（INT24） |
| 0x10 | Delta+BitPack+LZ4（复合编码） |
| 0x11 | Delta+BitPack+Zstd（复合编码） |
| 0x12 | FLAC PCM 单通道（int16/int24，每 Channel Chunk 独立 FLAC 流） |
| 0x13 | WavPack PCM 单通道（int16/int24） |
| 0x14 | FLAC PCM 多通道 Bundle（Block 级，见 §6.4） |
| 0x15 | Haar DWT 有损（阈值置零 + 粗量化，见 §6.5） |
| 0x16 | DCT-II 有损（按幅度保留系数，见 §6.5） |
| 0x17 | 二阶预测 + Rice 残差编码（int16/int24 无损） |
| 0x18 | 多通道参考残差 + Rice 编码（Block 级，int16/int24 无损） |

**时间戳存储策略**：

固定采样率场景下**默认不存储时间戳**，通过公式推导：

```
sample_time[i] = BlockStartTime + (SampleStartOffset + i) × (1_000_000 / SampleRate) μs
```

仅在以下情况显式存储（存为相对于 BlockStartTime 的偏移数组）：
- 数据存在丢包/缺失（gaps）
- 事件通道（非固定采样率）
- 降采样后的数据

### 5.5 Event Block

事件数据独立存放，不混在信号 Block 中：

#### Event Block Header（16 字节）

| Offset | Size | Field | Description |
|--------|------|-------|-------------|
| 0 | 8 | BlockStartTime | 事件块起始时间（μs UTC） |
| 8 | 4 | NumEvents | 事件数量 |
| 12 | 4 | BlockSize | 事件数据总大小 |

#### Event Record（变长，最小 24 字节）

| Offset | Size | Field | Description |
|--------|------|-------|-------------|
| 0 | 8 | Onset | 事件发生时间（μs UTC） |
| 8 | 8 | Duration | 持续时间（μs），0 表示瞬时 |
| 16 | 2 | ChannelID | 关联通道（0xFFFF = 全局） |
| 18 | 2 | CodeLen | 事件编码长度 |
| 20 | 2 | DescLen | 描述长度 |
| 22 | 2 | Reserved | 保留 |
| 24 | N | CodeBytes | 事件编码（如 `"S  1"`, `"seizure_onset"`） |
| 24+N | M | DescBytes | 描述文本 |

> N, M 均按 4 字节对齐

### 5.6 索引区

#### Block Index（M × 32 字节）

| Offset | Size | Field | Description |
|--------|------|-------|-------------|
| 0 | 8 | MinTime | Block 内最小时间 |
| 8 | 8 | MaxTime | Block 内最大时间 |
| 16 | 8 | Offset | Block 在文件中的偏移 |
| 24 | 4 | Size | Block 总大小 |
| 28 | 4 | Reserved | 保留 |

排序规则：按 `MinTime` 升序。

#### Channel Index（N × 48 字节）

| Offset | Size | Field | Description |
|--------|------|-------|-------------|
| 0 | 2 | ChannelID | 通道 ID |
| 2 | 2 | Reserved | 保留 |
| 4 | 4 | FirstBlockIdx | 首个 Block 索引 |
| 8 | 4 | NumBlocks | 覆盖 Block 数量 |
| 12 | 4 | Reserved2 | 保留 |
| 16 | 8 | TotalSamples | 本通道总采样点数 |
| 24 | 8 | DataSize | 压缩数据总大小 |
| 32 | 8 | MinTime | 通道数据起始时间（μs UTC） |
| 40 | 8 | MaxTime | 通道数据结束时间（μs UTC） |

> `Channel Index Entry` 固定 **48 字节**。

#### Event Index（K × 24 字节）

| Offset | Size | Field | Description |
|--------|------|-------|-------------|
| 0 | 8 | MinTime | 事件块最小时间 |
| 8 | 8 | MaxTime | 事件块最大时间 |
| 16 | 8 | Offset | 事件块偏移 |

#### Bloom Filters

每个通道一个 BloomFilter 位图，按时间分桶（如每 1 秒一个 bucket）。用于快速排除"某通道在某时间段无数据"的文件。

### 5.7 File Footer

固定 **32 字节**：

| Offset | Size | Field | Description |
|--------|------|-------|-------------|
| 0 | 8 | BlockIndexOffset | Block Index 偏移 |
| 8 | 8 | ChannelIndexOffset | Channel Index 偏移 |
| 16 | 8 | EventIndexOffset | Event Index 偏移（0 表示无） |
| 24 | 8 | BloomFilterOffset | Bloom Filter 偏移（0 表示无） |

### 5.8 格式版本兼容策略

- `Version` 采用主版本语义：不兼容变更必须升级主版本号。
- Reader 对未知 `Flags` 高位按“忽略但保留”处理；Writer 仅写当前已定义位。
- Reader 对未知 `CompressAlgo` 必须返回明确错误（不可静默降级）。
- 预留扩展区采用 TLV（Type-Length-Value）编码，旧版本可安全跳过未知类型。
- Compaction 是格式升级入口：读旧版本，按新版本重写输出文件。

### 5.9 Study 删除与 SSTable 回收（类 InfluxDB retention delete）

删除 study 时不立即 `unlink` 数据文件，而是：

1. **刷盘**：`FlushMemTable`（尽力把 MemTable 写入 SSTable；flush 成功时 `WAL.Checkpoint` 清旧段）。
2. **逻辑删除**：对每个 `SSTableRef.FilePath` 将 File Header `Flags` bit 4 置为 tombstone，并重算 Header CRC；`NewReader` 拒绝已 tombstone 的文件。
3. **入队**：在 `meta.db` 的 `pending_gc(file_path, deleted_at)` 记录待物理删除路径。
4. **内存与 WAL**：`DropStudy` 清空 MemTable；`WAL.RemoveStudy` 删除 `data/wal/<study_id>/`（含 checkpoint，避免孤儿 WAL 在重启后被误 replay）。
5. **元数据**：从 `studies` / `study_attrs` 移除 catalog。
6. **物理回收**：后台 `RunStorageGC`（`GCGracePeriod` 后）对到期条目执行 `os.Remove` 并 dequeue。

默认 `GCGracePeriod=24h`、`GCInterval=1h`；测试可将 grace 设为 0 并同步调用 `RunStorageGC`。

---

## 6. 压缩策略

### 6.1 多级压缩体系

```
Level 1: 信号级编码（通道内）
    ├── ADC_RAW: Delta → Bit-Pack
    ├── FLOAT:   Gorilla XOR
    ├── INT:     Delta-of-Delta → Simple8b
    └── EVENT:   RLE + Dictionary

Level 2: 块级压缩（可选二次压缩）
    ├── LZ4:  速度优先（L0/L1 热数据）
    └── Zstd: 压缩比优先（L2+ 冷数据）

Level 3: 跨通道压缩
    ├── FLAC Multi-Channel Bundle（§6.4，优先落地）
    └── 参考通道差分 / PCA（轻量级，远期）
```

### 6.2 各类型压缩流程

**ADC_RAW_INT16**：

```
Input:  [100, 102, 101, 103, 105, 104, 106]
Delta:  [100, 2, -1, 2, 2, -1, 2]        ← Step 1: 一阶差分
BitWidth: 3 bits（最大 delta=2, 需要 3 bits 包含有符号）
Pack:   [100:16bit] + [3bit, 3bit, 3bit, 3bit, 3bit, 3bit, 3bit]  ← Step 2: Bit-Pack
Optional: LZ4/Zstd 二次压缩              ← Step 3
```

**FLOAT32（Gorilla XOR）**：

```
Input:  [10.5, 10.52, 10.51, 10.53]
XOR:    相邻 float 的 IEEE754 位异或
        利用 EEG 信号缓变特性，XOR 后前导零多
Prefix: 记录前导零长度 + 有效位数
```

### 6.3 压缩率预估

| 数据类型 | 原始大小 | 压缩后 | 算法 |
|---------|---------|-------|------|
| EEG 32ch × 512Hz × 24h | ~3.4 GB | ~340 MB (~10×) | Delta+BitPack+LZ4 |
| Event 10k 条/小时 | ~1 MB | ~50 KB | RLE+Dict |
| Float 派生特征 | ~6.8 GB | ~1.7 GB (~4×) | Gorilla+XOR |

### 6.4 跨通道 FLAC Bundle（方案）

> **状态**：P0 已实现（MCFB 写入 + 全 Block/全通道解码）；P1 区间解码待做。  
> **动机**：当前 `0x12` 为每通道独立 mono FLAC，无法利用 FLAC 的通道间去相关（mid/side、joint stereo）。EEG 相邻电极高度相关，Block 内多通道交织编码有望再省 5–15% payload（对 INT24 不可能改变 ~40% raw 的数量级，但可缩小与单通道 delta 的差距）。

#### 6.4.1 设计原则

| 原则 | 说明 |
|------|------|
| 列式语义保留 | 逻辑上仍是「每通道一列」；物理上允许 Block 末尾挂一份共享 FLAC 载荷 |
| 向后兼容 | 旧文件仅含 `0x01`–`0x13`；新写入器在「bundle 更优」时才写 `0x14` |
| 与 `best` 共存 | Block 编码时同时尝试：逐通道最优（现有） vs 整 Block 多通道 FLAC，取 **Block 总字节更小** 的方案 |
| 查询优先 | P0 支持全 Block 解码后按通道切片；P1 支持按样本区间只解相关 FLAC frame |

#### 6.4.2 适用范围（Bundle 候选条件）

同一 Data Block 内，下列通道的 Column Chunk **同时满足** 时方可参与 Bundle：

1. **同一 `DataType`**：`ADC_RAW_INT16` 或 `ADC_RAW_INT24`（不混用）
2. **相同 `NumSamples`** 与 **`SampleStartOffset`**（无 gap、无多采样率）
3. **相同采样率**（Channel Directory 中 `SampleRate` 一致）
4. **通道数** ≥ 2，且 ≤ FLAC 上限 8（首期）；更多通道可拆为多个 Bundle 或回退单通道
5. **非 Event / Float** 通道不参与

不满足条件的通道仍走现有逐通道 codec（`0x01` / `0x05` / `0x12` 等）。

#### 6.4.3 Block 布局变更

在现有「Block Header → ChunkBitmap → Column Chunks → Footer」基础上，增加 **可选 Bundle 尾段**：

```
┌─────────────────────────────────────────────────────────────────┐
│ Block Header (32B)                                               │
├─────────────────────────────────────────────────────────────────┤
│ Chunk Bitmap                                                     │
├─────────────────────────────────────────────────────────────────┤
│ Column Chunk 0 … N-1   ← 参与 Bundle 的通道：见 6.4.4           │
├─────────────────────────────────────────────────────────────────┤
│ [可选] Block Bundle  ← magic MCFB，仅当本 Block 选用 0x14 时存在   │
├─────────────────────────────────────────────────────────────────┤
│ Footer (CRC32 + Padding)                                         │
└─────────────────────────────────────────────────────────────────┘
```

**Block Header 扩展（实现时二选一）**：

- **方案 A（推荐）**：`Reserved2`（offset 28）低 1 bit 为 `HasBundle`；Bundle 紧挨最后一个 Column Chunk，长度由 Bundle 头自描述。
- **方案 B**：Bump `SSTableVersion` 至 `0x03`，Block Header 增 4 字节 `BundleSize`。

首期建议 **方案 A**，避免动 File Header 版本；`HasBundle=0` 时与现格式完全一致。

#### 6.4.4 参与 Bundle 时 Column Chunk 语义

选用多通道 FLAC 后，**每个参与通道仍保留一条 Column Chunk**（便于 Channel Index、Bitmap、按通道定位 Block），但载荷改为 **引用型**：

| Chunk 字段 | 值 |
|------------|-----|
| `CompressAlgo` | `0x14` |
| `CompressedSize` | `0`（数据在 Block Bundle 内） |
| `UncompressedSize` | 本通道样本数 × 字节宽（与现语义一致） |
| Chunk Data | **8 字节** `BundleChannelDesc`（见下） |

```text
BundleChannelDesc (8 bytes):
  Offset  Size  Field
  0       2     BundleChannelIndex  # 在 Bundle 内子帧下标 0..N-1
  2       2     Reserved
  4       4     BundleDataOffset    # 相对 Block 起始的字节偏移，指向 MCFB 头（冗余校验，解码可忽略）
```

未参与 Bundle 的通道（不同 DataType、gap 等）仍写完整压缩载荷，与现逻辑相同。

#### 6.4.5 Block Bundle 二进制格式（MCFB）

```text
MCFB Header:
  Offset  Size  Field
  0       4     Magic = "MCFB"
  4       1     Version = 1
  5       1     BitsPerSample     # 16 或 24
  6       2     NumChannels
  8       4     SampleRate        # Hz, uint32 LE
  12      4     NumSamples        # 每通道样本数
  16      2     ChannelIDs[0]     # 按交织顺序排列
  ...     2×N   ChannelIDs[N-1]
  16+2N   4     FLACSize          # 后续 FLAC 流字节数
  20+2N   4     HeaderCRC32       # 覆盖 [0 .. 20+2N)

FLAC Payload:
  紧跟 MCFB 头之后，为标准 FLAC 流（`fLaC`），StreamInfo:
    - NChannels = NumChannels
    - BitsPerSample = 16 | 24
    - 帧内样本按 FLAC 规范交织：s0_ch0, s0_ch1, …, s1_ch0, …
  帧长：与 `segment_duration_sec × sample_rate` 对齐（与现有分段 delta 窗口一致，默认 1s）
  通道模式：首期 `ChannelsLR` 顺序映射；N>2 时用 `ChannelsMono` 多子帧、无 mid/side（实现简单）
  优化期：N=2 尝试 `ChannelsMidSide`；N≤8 评估 `joint stereo` 收益

Bundle Footer:
  4     CRC32   # 覆盖整个 MCFB（头 + FLAC）
```

**与现 `0x12` 单通道载荷的区别**：`0x12` 在 Chunk Data 内自带 8 字节 PCM 头 + mono FLAC；`0x14` 的 FLAC 只在 Block Bundle 出现一次。

#### 6.4.6 编码流程（Writer）

```text
WriteBlock(chunks):
  1. 按通道分组，找出满足 6.4.2 的 ADC 子集 S
  2. 对 S 中每个通道，用现有逻辑求逐通道最优 (algo_i, payload_i)
  3. 若 |S| ≥ 2：
       构造交织 PCM → encodeMultiChannelFLAC → bundlePayload
       若 len(bundlePayload) < sum(len(payload_i))：
         写 Block Bundle (MCFB)
         对 S 中每个通道写 CompressAlgo=0x14 + BundleChannelDesc
  4. 对其余通道写普通 Chunk
  5. 更新 Block Header HasBundle / BlockDataSize / CRC
```

`import_block_codec: best` 时，步骤 3 与逐通道 `best` **在同一 Block 维度比较总大小**；禁止「部分通道 bundle、部分通道 0x12 mono FLAC」混用同一 Bundle（要么整组 S 进 bundle，要么全部单通道）。

#### 6.4.7 解码流程（Reader）

**P0 — 全通道解码（导入验收 / 全 Block 导出）**

```text
ReadBlock(blockIdx):
  if HasBundle:
    解析 MCFB → 打开 FLAC 多通道流
    逐帧 ParseNext → 拆分到 [][]int32 per channel
  对每个 Column Chunk:
    if algo == 0x14:
      返回 bundle 解码结果[channelIndex][start:end]
    else:
      现有单通道解码
```

**P1 — 按索引区间查询（`ReadChannelByIndex(ch, start, end)`）**

```text
1. 定位 Block，读 Chunk：若 algo != 0x14，走现有 Range 解码
2. 若 algo == 0x14：
   a. 根据 [start,end) 与 SampleStartOffset 算样本区间
   b. 按 FLAC 帧边界对齐（用 StreamInfo.BlockSizeMax 或 SeekTable）
   c. 只解码覆盖该区间的帧；每帧取对应 BundleChannelIndex 子帧样本
   d. 拼接并 trim 到 [start,end)
```

**注意**：FLAC 帧内各子帧熵编码独立，**可只 materialize 目标通道子帧**（mewkiz/flac 已按子帧解析），不必把其它通道样本返回给调用方；但仍需读取整帧比特流（带宽开销可接受）。

**P2（可选）**：在 MCFB 内嵌 FLAC SEEKTABLE 或自研「帧偏移 → 文件偏移」表，加速大范围 seek。

#### 6.4.8 与现有 codec 的关系

| 编码 | 粒度 | 通道 | 何时选用 |
|------|------|------|----------|
| `0x01` / `0x10` / `0x11` | Chunk | 单通道 | 缓变 EEG、INT16 主力 |
| `0x05` | Chunk | 单通道 | INT24 局部动态范围小 |
| `0x12` | Chunk | 单通道 mono FLAC | 单通道 high-entropy 段；**Bundle 未胜出时的 FLAC 形态** |
| `0x14` | Block | 多通道 FLAC | 整 Block ADC 子集交织后更小 |
| `0x13` | Chunk | 单通道 | 同 `0x12`；多通道 WavPack Bundle 可另立 |
| `0x15` | Chunk | 单通道 | Haar DWT 有损（§6.5） |
| `0x16` | Chunk | 单通道 | DCT-II 有损（§6.5） |
| `0x17` | Chunk | 单通道 | 二阶预测残差小的 int16/int24 EEG 段 |
| `0x18` | Block | 多通道 | 同采样率/同长度通道，跨通道残差更小 |

单通道 `0x12` **保留**，不删除：用于非 Bundle 块、单通道 Study、或 Bundle 候选不满足时。

#### 6.4.9 预期收益与风险

| 项 | 评估 |
|----|------|
| 压缩率 | 8ch BDF 场景：payload 可能再降 **3–8%**（相对现 4.45MB 量级）；难突破 INT24 ~40% raw 天花板 |
| 编码 CPU | 多通道 FLAC 帧更大，编码略慢；仅 `import` / `compact` 路径默认可接受 |
| 解码 CPU | 单通道查询需解帧但不需输出其它通道；比「整文件 FLAC」省内存 |
| 实现复杂度 | 中：Writer 分组 + MCFB；Reader bundle 缓存（Block 级 LRU） |
| 风险 | 通道不齐/gap 时回退逻辑需测；`ChannelID` 顺序必须与交织顺序一致 |

#### 6.4.10 实施分期

| 阶段 | 内容 | 验收 |
|------|------|------|
| **P0** | `encodeMultiChannelFLAC` / MCFB 写入；`0x14` 引用 Chunk；Reader 全 Block 解码 | `data.edf` 往返；体积 ≤ 逐通道 best |
| **P1** | `ReadChannelByIndex` 区间解码 + Bundle Block 缓存 | `reader_test` 部分区间；与全量解码一致 |
| **P2** | SeekTable、compact 重写 bundle、WavPack `0x15` 对称方案 | 大文件随机查询延迟 |

#### 6.4.11 配置

```yaml
storage:
  import_block_codec: best          # 已支持；实现 0x14 后自动纳入 Block 级比较
  multichannel_flac_min_channels: 2 # 少于 2 通道不写 Bundle
  multichannel_flac_max_channels: 8 # 首期上限，与 FLAC subset 对齐
```

无需新增顶层 codec 枚举；`best` 在 Block 写入层扩展候选即可。显式 `flac` 可定义为「强制尝试 Bundle（若可）否则 mono 0x12」。

### 6.5 频域变换有损编码（Transform-Based Lossy）

脑电为非平稳信号，频域变换可在牺牲精度的前提下显著减小体积。与无损 `0x12`–`0x14` 互斥：启用有损时跳过 delta/FLAC 候选。

#### 6.5.1 算法

| 编码 | 方法 | 适用场景 |
|------|------|----------|
| `0x15` DWT | 多级 Haar 小波分解 → 高频 detail 硬阈值置零 → int16 粗量化 → 分段 zstd | 肌电等高频噪声占比大；保留 α/β/θ/δ 近似系数 |
| `0x16` DCT | DCT-II（类 JPEG）→ 按幅度保留 top-k 系数 → 分段 zstd | 缓变段、局部频谱集中 |

默认参数（`LossyParams`）：

- DWT：`levels=3`，`threshold_ratio=0.05`（\|c\| < 5%×max\|detail\| 置零）
- DCT：`keep_ratio=0.15`（保留 15% 系数）

分段长度与无损一致：`segment_samples = sample_rate × segment_duration_sec`（向上取 2 的幂）。

#### 6.5.2 线格式（Chunk Data）

```
[16B lossy header]
  NumSamples   u32
  SampleRate   u32
  SegmentSize  u32
  Levels       u8   (DWT only)
  Method       u8   (1=DWT, 2=DCT)
  ParamPermil  u16  (threshold/keep × 1000)
[varint num_segments]
  repeat:
    [varint zstd_len][zstd(segment_payload)]
```

- DWT segment：`float32 scale` + int16 量化系数列
- DCT segment：`u16 keep` + `float32 scale` + `(idx, quant)×keep`

#### 6.5.3 读写路径

- **写入**：`import_lossy_codec: dwt|dct` 时，`encodeChunkPayload` 对 INT16/INT24 走 `EncodeLossy*`；`CompressAlgo=0x15|0x16`
- **读取**：`decodeChunkPayload` 识别 `0x15|0x16`；区间查询先全段解码再切片（P1 可优化）

#### 6.5.4 配置

```yaml
storage:
  import_lossy_codec: none   # none | dwt | dct
  segment_duration_sec: 1.0
```

有损与 `import_block_codec` 独立：有损开启时忽略 `best/flac` 等无损选择。

---

## 7. 索引系统

### 7.1 Study 属性倒排索引

用于通过属性快速定位 Study：

```go
type StudyIndex struct {
    // 主索引: "attr_name=attr_value" → StudyID 位图
    postings map[string]*roaring.Bitmap
    
    // 辅助结构：每个 Study 当前属性快照（更新时删除旧索引）
    studyAttrs map[string]map[string]string
    
    // 时间范围索引（按天/周分桶）
    timeIndex *TimeRangeIndex
}
```

使用 **Roaring Bitmap** 存储 StudyID 集合：
- 稀疏集合存储紧凑（10 万 ID 只占几十 KB）
- 集合操作（AND/OR/NOT）比哈希表快 10-100×
- Go 实现：`github.com/RoaringBitmap/roaring`

**索引示例**：

```
"lab=PKU"              → {study_001, study_005, study_012}
"paradigm=oddball"     → {study_001, study_003, study_005}
"condition=baseline"   → {study_001, study_002, study_003}

查询 "lab=PKU AND paradigm=oddball":
    AND({001,005,012}, {001,003,005}) = {001, 005}
```

### 7.2 SSTable 内部索引

| 索引类型 | 用途 | 位置 |
|---------|------|------|
| **Block Index** | 按时间范围定位 Block | SSTable 文件尾部 |
| **Channel Index** | 按通道定位其 Block 范围 | SSTable 文件尾部 |
| **Event Index** | 按时间定位 Event Block | SSTable 文件尾部 |
| **Bloom Filter** | 快速排除不含目标数据的文件 | SSTable 文件尾部 |
| **Indirect Index** | 内存中的二级索引，加速二分查找 | 加载时构建 |

---

## 8. 数据导入

### 8.1 EDF 导入

EDF 与 SSTable 的结构对应关系：

| EDF 结构 | SSTable 对应 |
|---------|-------------|
| Header（256 + ns×256） | Channel Directory（N × 256） |
| Data Record（固定时长） | Data Block（固定时间窗口） |
| 行存储（interleaved） | 列存储（Column Chunk） |
| 无压缩 | Delta+BitPack+LZ4 |
| EDF+ TAL 注释 | Event Block |

导入流程：

```
EDF File
    │
    ├── Parse Header → Channel Directory
    │
    ├── Per Data Record (e.g., 1 second)
    │       │
    │       ├── De-interleave: 行存储 → 列存储
    │       ├── Per Channel: Delta + Bit-Pack
    │       ├── Build Column Chunk
    │       └── Accumulate to Block
    │
    ├── Parse TAL → Event Records
    │
    └── Flush Block + Event Block → SSTable
```

### 8.2 FIF 导入

- FIF 为 MNE-Python 原生格式，树状 Tag 结构
- 策略：调用 MNE C 库或纯 Go 解析
- 大文件（>2GB split）需合并处理

### 8.3 CDT 导入

- Natus/Nicolet 闭源格式
- 策略：依赖官方 SDK 转换为中间格式，再批量写入
- 或作为远期功能，优先级较低

---

## 9. 查询引擎

### 9.1 查询类型

```sql
-- 类型 1: 单 Study 原始数据范围查询
SELECT EEG_F3, EEG_F4 FROM study_xxx
WHERE time BETWEEN '2024-01-01T00:00:00' AND '2024-01-01T01:00:00'

-- 类型 2: 跨 Study 属性过滤 + 数据聚合
SELECT EEG_Cz FROM studies
WHERE attributes.paradigm = 'oddball'
  AND attributes.condition = 'baseline'
  AND time BETWEEN t1 AND t2

-- 类型 3: 事件查询
SELECT * FROM events
WHERE study_id = 'xxx' AND code = 'seizure'

-- 类型 4: 降采样查询（可视化）
SELECT decimate(EEG_F3, factor=10) FROM study_xxx
WHERE time BETWEEN t1 AND t2

-- 类型 5: AI 批量读取（Tensor 接口）
LOAD study_xxx AS tensor(shape=[channels, samples], dtype=float32)
```

### 9.2 查询执行流程

```go
func (db *EEGDatabase) Query(req QueryRequest) (*QueryResult, error) {
    // Step 1: Study 属性索引过滤
    studyIDs := db.studyIndex.FindStudies(req.AttrFilter)
    
    // Step 2: 时间范围过滤，获取 SSTable 文件列表
    var sstables []SSTableRef
    for _, id := range studyIDs {
        study := db.meta.GetStudy(id)
        refs := study.FilterSSTables(req.TimeRange)
        sstables = append(sstables, refs...)
    }
    
    // Step 3: 并行读取 SSTable
    var chunks []DataChunk
    for _, ref := range sstables {
        reader := db.storage.GetReader(ref.FilePath)
        // BloomFilter 快速排除
        if !reader.BloomFilter.MaybeContains(req.Channels, req.TimeRange) {
            continue
        }
        // 定位 Block/Chunk，解压
        chunk := reader.Query(req.Channels, req.TimeRange)
        chunks = append(chunks, chunk)
    }
    
    // Step 4: 合并、排序、返回
    return mergeChunks(chunks), nil
}
```

### 9.3 查询资源治理（生产必需）

- 单查询超时（默认 30s，可配置）
- 单查询内存上限（防止跨 Study 大范围拉取 OOM）
- 并发查询配额（按租户/用户限流）
- 可取消查询（HTTP/gRPC cancel token）
- 大结果集分块返回（streaming page/chunk）

---

## 10. AI 与大数据接口

### 10.1 原生支持

| 场景 | 接口 | 说明 |
|------|------|------|
| PyTorch 训练 | `db.LoadTensor(studyID, channels, timeRange)` | 返回共享内存 Tensor |
| Pandas 分析 | `db.ToArrow()` → Arrow Table → DataFrame | 零拷贝转换 |
| Spark/Flink | Arrow Flight 协议 | 流式读取 |
| 大模型预训练 | Chunk Iterator，滑动窗口读取 | 按窗口批量产出 |

### 10.2 Zero-Copy 读取流程

```
SSTable 文件（mmap）
    │
    ▼
定位 ColumnChunk 偏移 → 直接指向 mmap 内存
    │
    ▼
解压引擎（SIMD）→ 写入预分配的 Arrow Buffer
    │
    ▼
Arrow RecordBatch（共享内存）
    │
    ▼
PyTorch DataLoader / NumPy ndarray
```

### 10.3 特征工程加速（远期）

在 Compaction 阶段预计算常用特征：
- 功率谱密度（PSD）每窗口缓存
- 带通滤波结果（可选物化）
- 事件密度直方图

---

## 11. 分布式架构（远期）

### 11.1 分片策略

| 维度 | 策略 |
|------|------|
| **Study 级分片** | 一个 Study 不跨节点（便于独立管理） |
| **通道级分片** | 大 Study（高密度 EEG 256ch）按通道子集水平拆分 |
| **冷热分层** | L0/L1 本地 SSD，L2+ 对象存储（S3/OSS） |

### 11.2 架构示意

```
┌─────────────────────────────────────────────────────────────┐
│                    元数据节点（Metadata Node）                │
│  - Study Catalog + 属性索引                                  │
│  - Study → Node 映射表                                       │
│  - 全局 Schema 管理                                          │
└─────────────────────────────────────────────────────────────┘
                              │
        ┌─────────────────────┼─────────────────────┐
        ▼                     ▼                     ▼
┌───────────────┐    ┌───────────────┐    ┌───────────────┐
│  Storage Node 1│    │  Storage Node 2│    │  Storage Node N│
│  Studies A-C   │    │  Studies D-F   │    │  Studies X-Z   │
│  ├─ WAL        │    │  ├─ WAL        │    │  ├─ WAL        │
│  ├─ L0 SSTable │    │  ├─ L0 SSTable │    │  ├─ L0 SSTable │
│  └─ L1 SSTable │    │  └─ L1 SSTable │    │  └─ L1 SSTable │
└───────────────┘    └───────────────┘    └───────────────┘
```

### 11.3 一致性

- 元数据：Raft 强一致（线性一致读写）
- 数据文件：多副本最终一致（以版本号 + 校验和收敛）
- 写入确认：
  - `strict`：主副本 + 至少 1 个从副本落盘后 ACK
  - `eventual`：主副本落盘即 ACK（后台复制）
- 读取策略：
  - 默认 `read-after-write` 走主副本
  - AI 批量读取可走 follower（允许受控陈旧读）

---

## 12. 模块划分

```
eegdb/
├── api/                    # gRPC/REST API
│   ├── ingest.proto        # 流式写入 + 批量导入
│   ├── query.proto         # 查询接口
│   └── tensor.proto        # AI 批量读取
│
├── meta/                   # 元数据管理层
│   ├── study.go            # Study 实体定义
│   ├── store.go            # Study CRUD（SQLite meta.db）
│   └── index.go            # 属性倒排索引（study_attrs 表）
│
├── engine/                 # 存储引擎核心
│   ├── wal/                # Write-Ahead Log
│   ├── memtable/           # 内存表（跳表）
│   ├── sstable/            # SSTable 读写
│   │   ├── writer.go       # SSTable 写入器
│   │   ├── reader.go       # SSTable 读取器（mmap）
│   │   ├── layout.go       # 二进制布局定义
│   │   └── compressor.go   # 压缩/解压
│   ├── compaction/         # 分层合并（L0→L1→L2）
│   └── shard/              # 时间分片管理
│
├── index/                  # SSTable 内部索引
│   ├── block_index.go      # Block 时间索引
│   ├── channel_index.go    # 通道索引
│   └── bloom/              # Bloom Filter
│
├── query/                  # 查询引擎
│   ├── planner.go          # 查询计划
│   ├── executor.go         # 执行器
│   └── aggregator.go       # 降采样/聚合
│
├── ingest/                 # 数据接入
│   ├── stream/             # 实时流式写入
│   ├── edf_importer.go     # EDF/EDF+ 导入
│   ├── fif_importer.go     # FIF 导入
│   └── cdt_importer.go     # CDT 导入
│
├── arrow/                  # Arrow 格式桥接
│   ├── record.go           # Arrow RecordBatch 构建
│   └── tensor.go           # NumPy/PyTorch Tensor 导出
│
├── cluster/                # 分布式（远期）
│   ├── raft/               # 共识算法
│   ├── partition/          # 数据分片
│   └── replication/        # 副本管理
│
└── cmd/
    └── eegdb-server/       # 主服务入口
```

---

## 13. 功能优先级与路线图

### 13.1 优先级分级

| 级别 | 定义 |
|------|------|
| **P0** | 核心 MVP，没有它产品不成立 |
| **P1** | 关键路径，P0 完成后立即跟进 |
| **P2** | 增强体验，有 workaround |
| **P3** | 远期规划，需前面阶段打基础 |
| **P4** | 暂缓/观望 |

### 13.2 详细优先级

#### 存储引擎（Engine）

| 功能 | 优先级 | 说明 |
|------|--------|------|
| SSTable 文件格式 | 🔴 P0 | 整个系统的物理基石 |
| WAL | 🔴 P0 | 保证数据不丢 |
| MemTable + Flush | 🔴 P0 | 写性能关键 |
| SSTable 读取（mmap + 解压） | 🔴 P0 | 数据库可用性 |
| Channel Directory | 🔴 P0 | EEG 语义核心 |
| 强时间对齐 Block 切分 | 🔴 P0 | EDF 兼容性 |
| Compaction（L0→L1→L2） | 🟠 P1 | 初期数据量小可延后 |
| Tombstone/删除 | 🟠 P1 | 删除 study 时 header 打 tombstone，`pending_gc` 延迟 `os.Remove` |
| Retention Policy | 🟡 P2 | 可手动删 |

#### 数据类型与压缩

| 功能 | 优先级 | 说明 |
|------|--------|------|
| ADC_RAW_INT16 | 🔴 P0 | 90% 设备输出 |
| 隐式时间戳推导 | 🔴 P0 | 50% 空间节省 |
| Delta + Bit-Pack | 🔴 P0 | 核心压缩 |
| FLOAT32 | 🟠 P1 | 预处理后数据 |
| EVENT | 🟠 P1 | 事件标记必备 |
| LZ4 二次压缩 | 🟠 P1 | 2-3× 额外压缩 |
| Gorilla XOR | 🟠 P1 | Float 必备 |
| Zstd 冷压缩 | 🟠 P1 | L1+ 压缩 + EDF 导入 best 模式 ✅ |
| 跨通道差分 | 🟡 P2 | 收益不确定 |

#### 数据导入

| 功能 | 优先级 | 说明 |
|------|--------|------|
| EDF 批量导入 | 🔴 P0 | 最高频入口 |
| EDF+ Annotation | 🟠 P1 | 事件数据 |
| FIF 导入 | 🟠 P1 | MNE 生态 |
| CDT 导入 | 🟡 P2 | 闭源格式 |
| 导入进度/断点续传 | 🟠 P1 | 大文件必需 |

#### 实时上传

| 功能 | 优先级 | 说明 |
|------|--------|------|
| TCP/HTTP 流式写入 | 🟠 P1 | 临床监测需要 |
| 环形缓冲区（多通道对齐） | 🟠 P1 | 不同通道到达不一致 |
| gRPC 双向流 | 🟡 P2 | 高性能但非必需 |
| 采样率自动检测 | 🟠 P1 | 设备配置错误告警 |
| 实时降采样 | 🟡 P2 | 可视化用 |

#### 查询引擎

| 功能 | 优先级 | 说明 |
|------|--------|------|
| 按时间范围查询 | 🔴 P0 | 最基本 |
| 按通道查询 | 🔴 P0 | EEG 必按通道分析 |
| 物理值自动转换 | 🟠 P1 | 返回 μV 比 raw int 友好 |
| 按事件查询 | 🟠 P1 | 癫痫发作片段 |
| 降采样查询 | 🟠 P1 | 可视化不需要全精度 |
| 多通道并行查询 | 🟠 P1 | 32 通道一起查 |
| SQL-like 语法 | 🟡 P2 | REST API 初期够用 |
| 聚合查询（PSD） | 🟡 P2 | 应用层可做 |

#### 索引系统

| 功能 | 优先级 | 说明 |
|------|--------|------|
| Study 属性倒排索引 | 🔴 P0 | 核心检索能力 |
| SSTable Block Index | 🔴 P0 | 时间范围定位 |
| SSTable Channel Index | 🔴 P0 | 通道定位 |
| 内存间接索引 | 🔴 P0 | 启动加载 |
| Event 倒排索引 | 🟠 P1 | 事件查询性能 |
| Bloom Filter | 🟡 P2 | 分布式收益大 |
| 全文检索 | 🟢 P3 | 可用 ES 替代 |

#### AI / 大数据

| 功能 | 优先级 | 说明 |
|------|--------|------|
| Arrow RecordBatch 导出 | 🟠 P1 | 大数据生态入口 |
| NumPy ndarray 零拷贝 | 🟠 P1 | Python 科研刚需 |
| Chunk Iterator | 🟠 P1 | 模型训练基本接口 |
| PyTorch DataLoader | 🟡 P2 | 用户可自己包装 |
| GPU Direct Storage | 🟢 P3 | 高端需求 |
| 预计算特征 | 🟢 P3 | 增值服务 |

#### 分布式

| 功能 | 优先级 | 说明 |
|------|--------|------|
| Study 级分片（单机多盘） | 🟠 P1 | 容量扩展 |
| Raft 元数据集群 | 🟢 P3 | 分布式前提 |
| SSTable 跨节点复制 | 🟢 P3 | 高可用 |
| 对象存储冷分层 | 🟡 P2 | 成本优化 |
| 分布式查询 | 🟢 P3 | 大数据量时需要 |
| 多租户 | ⚪ P4 | 云平台需求 |

### 13.3 四阶段路线图

```
Phase 1: 单机内核（2-3 个月）—— "能存能取"
├── SSTable 格式 + WAL + MemTable + Flush
├── ADC_RAW_INT16 + 隐式时间戳 + Delta+BitPack
├── Block Index + Channel Index + mmap 读取
├── Study CRUD + 属性倒排索引
├── EDF 批量导入
└── 基础查询 API（Study 属性过滤 + 时间范围 + 通道）

Phase 2: 生产可用（2 个月）—— "科研友好"
├── 实时流式写入（TCP/HTTP）
├── FLOAT32 + EVENT 类型 + LZ4/Gorilla
├── EDF+ Annotation + FIF 导入
├── Arrow/NumPy 零拷贝导出
├── 降采样查询 + 事件查询
├── Compaction（L0→L1→L2）
└── 导入断点续传

Phase 3: AI 原生（2 个月）—— "大模型就绪"
├── Zstd 冷压缩 + S3 冷分层
├── Chunk Iterator（滑动窗口）
├── PyTorch/TF DataLoader 插件
├── Bloom Filter + Event 倒排索引
├── 聚合查询（PSD/频段能量）
└── 审计日志

Phase 4: 分布式（4-6 个月）—— "企业级"
├── Raft 元数据集群
├── 跨节点 SSTable 复制
├── 分布式查询引擎
├── GPU Direct Storage
└── Web UI / FDA 合规
```

### 13.4 MVP 最小清单

如果资源极度有限，只保留以下功能：

| # | 功能 | 验收标准 |
|---|------|---------|
| 1 | SSTable 写入 | 能写入 32ch × 512Hz 数据，生成 `.edb` 文件 |
| 2 | SSTable 读取 | mmap 读取，按通道+时间范围返回原始样本 |
| 3 | Study 创建 + 属性索引 | 能创建带属性的 Study，能通过属性检索 |
| 4 | EDF 导入 → Study | 导入 24h EDF，空间占用 < 原文件 20% |
| 5 | EDF 导出 | 从 `.edb` 导出回 EDF，数据逐点一致 |
| 6 | 基础查询 | REST API：属性过滤 + 时间范围 + 通道 |

---

## 14. 与 InfluxDB / EDF 的对比

### 14.1 与 InfluxDB TSM

| 特性 | InfluxDB TSM | EEGDB |
|------|-------------|-------|
| 核心实体 | Measurement + Tags + Series | Study（带属性的采集实体） |
| 数据组织 | 按 seriesKey+field 分组 Block | 按时间窗口 + 通道分组 Block |
| 时间戳 | 逐点存储（压缩后） | 默认隐式推导，缺失时显式存储 |
| 索引 Key | seriesKey（string） | ChannelID（uint16） |
| 数据对齐 | 无（任意时间戳） | 强时间对齐（固定采样率） |
| 事件支持 | 无原生支持 | 原生 Event Block |
| BloomFilter | 无（文件级） | 通道级 + 时间桶 |
| AI 零拷贝 | 需转换 | 原生 Arrow 导出 |

### 14.2 与 EDF

| 特性 | EDF | EEGDB |
|------|-----|-------|
| 存储方式 | 文件 | 数据库（SSTable） |
| 结构 | Header + Data Records | SSTable（Header + Blocks + Index + Footer） |
| 存储模型 | 行存储（interleaved） | 列存储（Column Chunk） |
| 压缩 | 无 | Delta+BitPack+LZ4/Zstd（~10×） |
| 检索 | 文件系统遍历 | 属性倒排索引 + 时间索引 |
| 查询 | 加载整个文件 | 按需读取 Block/Chunk |
| 事件 | EDF+ TAL（120 字节/通道/记录） | 独立 Event Block |
| 导出 | 本身就是格式 | 可无损导出回 EDF |

---

## 附录 A：关键实现决策

| 决策点 | 选择 | 理由 |
|--------|------|------|
| MemTable 结构 | 跳表（每通道独立） | 减少锁竞争，实现简单 |
| 时间戳精度 | μs（微秒） | ns 对 EEG 过剩，μs 省空间 |
| 压缩算法 | 分层：L0 LZ4，LN Zstd | 热数据速度优先，冷数据压缩比优先 |
| 通道不同采样率 | 独立 Column Chunk | 避免插值失真 |
| 事件存储 | 独立 Event Block | 事件查询不扫信号数据 |
| 分布式一致性 | 元数据强一致 + 数据文件最终一致 | 兼顾控制面正确性与数据面吞吐 |
| 元数据存储 | SQLite (WAL) | Study payload + study_attrs EAV 索引，事务一致 |
| StudyID 生成 | 服务端 Snowflake | 全局唯一、单调；客户端不可指定 |

## 附录 B：文件大小估算

以 **32 通道 EEG，512Hz，24 小时** 为例：

| 部分 | 大小 |
|------|------|
| File Header | 64 B |
| Channel Directory（32 × 256B） | 8 KB |
| Data Blocks（原始 ~2.8 GB） | ~280 MB（压缩后，~10×） |
| Block Index（86400 × 32B） | ~2.7 MB |
| Channel Index（32 × 48B） | ~1.5 KB |
| Event Index（10k 事件） | ~240 KB |
| Bloom Filters（32 × 10KB） | ~320 KB |
| Footer | 32 B |
| **总计** | **~283 MB** |

对比原始 EDF（无压缩）：~2.8 GB + Header。
