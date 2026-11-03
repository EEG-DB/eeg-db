# EEGDB 测试策略文档

> 按模块划分的测试方法、测试用例设计、工具链与验收标准

> 当前存储引擎代码和 `pkg/db`、`pkg/meta`、`pkg/engine`、`pkg/ingest` 等测试位于独立的 `eegdb-storage` 仓库。本文提到这些包时，指的是该仓库；EEGDB 服务端测试仍在本仓库运行。

---

## 目录

- [1. 总体测试原则](#1-总体测试原则)
  - [1.3 测试数据](#13-测试数据)
  - [1.4 Phase 1 已实现测试](#14-phase-1-已实现测试快速索引)
- [2. Meta / Study 模块](#2-meta--study-模块)
- [3. SSTable 存储引擎](#3-sstable-存储引擎)
- [4. 压缩模块](#4-压缩模块)
- [5. 索引模块](#5-索引模块)
- [6. 数据导入模块](#6-数据导入模块)
- [7. 查询引擎](#7-查询引擎)
- [8. WAL / MemTable](#8-wal--memtable)
- [9. Compaction](#9-compaction)
- [10. API / 服务端](#10-api--服务端)
- [11. 集成测试](#11-集成测试)
- [12. 性能基准测试](#12-性能基准测试)
- [13. 数据完整性与容错测试](#13-数据完整性与容错测试)
- [14. CI/CD 测试流水线](#14-cicd-测试流水线)

---

## 1. 总体测试原则

### 1.1 测试金字塔

```
        /\
       /  \     E2E 测试（少量，验证完整链路）
      /----\        └── 导入→查询→导出→逐点比对
     /      \   集成测试（中等，验证模块协作）
    /--------\      └── Study+SSTable+索引+查询
   /          \  单元测试（大量，验证单一模块）
  /------------\     └── 每个函数、边界条件、错误处理
```

### 1.2 测试工具链

| 工具/库 | 用途 | 引入阶段 |
|---------|------|---------|
| `testing` | Go 标准库，单元测试 | P0 |
| `testify` | 断言库（assert/require） | P0 |
| `gomock` / `mockery` | 接口 Mock | P1 |
| `testing/fstest` | 文件系统测试 | P0 |
| `testing/quick` | 属性测试（随机输入） | P1 |
| `go test -fuzz` | 模糊测试（Go 1.18+） | P1 |
| `pkg/profile` | CPU/Mem 性能分析 | P1 |
| `benchart` | Benchmark 可视化 | P2 |
| `testcontainers-go` | 集成测试（数据库、对象存储） | P2 |

### 1.3 测试数据

#### 元数据（SQLite，无 JSON testdata）

Phase 1 起，Study 元数据与属性索引持久化在 **`{dataDir}/meta/meta.db`**（SQLite），**不再**使用：

- `test_data/meta/*.json` 或任意预置 Study JSON
- 启动时扫描目录、自动 JSON 导入
- 基于 JSON 文件 + 内存倒排索引的测试夹具

`eegdb-storage/pkg/meta` 测试统一用 **`t.TempDir()`** 建库，`initializeSchema()` 在单个事务中创建当前完整元数据 Schema，并通过 SQLite `user_version` 标记当前版本。参见 `eegdb-storage/pkg/meta/migrate_test.go`、`store_test.go`。

#### 单测数据目录布局

每个 DB/API 测试用例在临时目录中自包含，典型结构：

```
{tmpdir}/
├── meta/meta.db          # SQLite 元数据 + 属性索引
├── wal/{study_id}/       # WAL 段文件（.wal）
└── sstables/*.edb       # MemTable flush 或 EDF 导入产物
```

`eegdb-storage/pkg/db` 测试使用 `openTestDB(t)` 或显式 `db.Open(db.Options{DataDir: t.TempDir(), ...})`。验证 **WAL 重开恢复** 时，测试文件通过包内辅助函数 `openWithoutFlushOnClose(opts)` 设置未导出的关闭行为；`SkipFlushOnClose` 不属于公开数据库选项。

#### EDF 与二进制向量（可选，当前未入库）

存储仓库 **尚未** 提交根目录 `testdata/`。EDF 相关用例在 `eegdb-storage/pkg/db/db_test.go`、`eegdb-storage/pkg/ingest/edf_test.go` 中通过 **helper 动态生成** 最小合法 EDF（如 `createEDFFile`），不依赖外部大文件。

后续若做大规模/损坏文件压测，可再引入（建议 `git-lfs` 管理大 EDF）：

```
testdata/                 # 可选
├── edf/                  # 标准规模、EDF+、多采样率、corrupted/
├── vectors/              # 压缩算法固定输入/期望输出
└── golden/               # 查询或导出金标准（.edb / 二进制快照）
```

> **说明**：旧文档中的 `golden/study_xxx_query_t1_t2.json` 指「查询结果 JSON 快照」；元数据层已改为 SQLite，**不应**再为 Study 元数据维护 JSON golden 文件。

### 1.4 Phase 1 已实现测试（快速索引）

| 包 | 测试文件 | 覆盖要点 |
|----|----------|----------|
| `pkg/meta` | `store_test.go`, `store_get_all_test.go`, `index_test.go`, `migrate_test.go` | CRUD、持久化、`FindStudies` AND 语义、Schema 初始化 |
| `pkg/db` | `db_test.go`, `database_resilience_test.go`, `wal_recovery_integration_test.go` | 实时写入/flush/查询、EDF 导入、重开持久化、**WAL 恢复**、**WriteSampleBatch** |
| `pkg/engine` | `wal_test.go`, `memtable_test.go`, `memtable_manager_lifecycle_test.go` | WAL 读写恢复、**Checkpoint 后序列号单调**、MemTable flush |
| `pkg/sstable` | `sstable_test.go`, `reader_test.go` | 布局往返、多 Block、CRC、按 index 读取 |
| `github.com/eegdb/eegdb-codec/pkg/codec` | codec tests in `eegdb-codec` repo | 编解码往返与边界（EEGDB 通过 `eegcodec` 别名调用） |
| `pkg/ingest` | `edf_test.go`, `edf_export_test.go` | EDF 导入/导出、动态 EDF fixture |
| `tests/integration/httpapi` | `server_test.go`, `admin_logging_test.go` | HTTP Study CRUD、查询、**batch**、EDF、admin logging |
| `internal/transport/httpapi`, `internal/transport/tcpapi` | `protobuf_*_test.go` | 生成的 Protobuf v1 消息、HTTP 写入与 EDB/TCP 帧 |
| `pkg/domain` | `types_test.go` | 共享领域类型 |
| `pkg/logging` | `logger_test.go`, `perf_test.go`, `settings_test.go`, `manager_test.go` | slog、性能日志配置、日志文件生命周期 |

运行全部单元测试：

```bash
export GOROOT="$HOME/go" GOPATH="$HOME/gopath"
export PATH="$GOROOT/bin:$GOPATH/bin:$PATH"

cd /path/to/EEGDB
go test ./... -count=1
```

存储模块测试需要在其独立仓库执行：

```bash
cd /path/to/eegdb-storage
go test ./... -count=1
```

---

## 2. Meta / Study 模块

### 2.0 当前实现（Phase 1）

| 项 | 实现 |
|----|------|
| 存储 | SQLite 单文件 `{metaDir}/meta.db`（`modernc.org/sqlite`） |
| Study 行 | `studies` 表（JSON 列存 channels / sstable_refs 等结构化字段） |
| 属性检索 | `study_attrs` EAV + `pkg/meta/index.go` SQL 倒排（AND 语义） |
| 测试夹具 | `t.TempDir()` + `NewStore(dir)`，**无** JSON 文件导入 |
| 事务写索引 | `CreateWithIndex` / `UpdateWithIndex` / `DeleteWithIndex` |

### 2.1 测试目标

- Study CRUD 正确性
- 属性索引的增删改查一致性
- 并发安全（多 goroutine 创建/更新 Study）

### 2.2 单元测试

```go
// study_test.go
func TestStudyCreate(t *testing.T) {
    db := newTestDB(t)
    
    study, err := db.CreateStudy(StudyDef{
        StudyID: "test_001",
        Attributes: StudyAttrs{
            Lab: "PKU",
            Paradigm: "oddball",
        },
    })
    require.NoError(t, err)
    assert.Equal(t, "test_001", study.StudyID)
    assert.Equal(t, "PKU", study.Attributes.Lab)
}

func TestStudyCreateDuplicateID(t *testing.T) {
    db := newTestDB(t)
    db.CreateStudy(StudyDef{StudyID: "dup"})
    
    _, err := db.CreateStudy(StudyDef{StudyID: "dup"})
    assert.ErrorIs(t, err, ErrStudyExists)
}

func TestStudyUpdateAttributes(t *testing.T) {
    db := newTestDB(t)
    db.CreateStudy(StudyDef{
        StudyID: "test",
        Attributes: StudyAttrs{Lab: "PKU"},
    })
    
    // 更新属性
    err := db.UpdateStudyAttributes("test", StudyAttrs{Lab: "MIT"})
    require.NoError(t, err)
    
    // 验证索引更新：旧索引 "lab=PKU" 不应包含 test
    studies := db.FindStudiesByAttr("lab", "PKU")
    assert.NotContains(t, studies, "test")
    
    // 新索引 "lab=MIT" 应包含 test
    studies = db.FindStudiesByAttr("lab", "MIT")
    assert.Contains(t, studies, "test")
}

func TestStudyDeleteCascade(t *testing.T) {
    // 删除 Study 后，其 SSTable 文件引用应被清理
    // 属性索引中不应再出现
}
```

### 2.3 并发测试

```go
func TestStudyCreateConcurrent(t *testing.T) {
    db := newTestDB(t)
    
    var wg sync.WaitGroup
    for i := 0; i < 100; i++ {
        wg.Add(1)
        go func(id int) {
            defer wg.Done()
            _, _ = db.CreateStudy(StudyDef{
                StudyID: fmt.Sprintf("concurrent_%d", id),
            })
        }(i)
    }
    wg.Wait()
    
    // 验证 100 个 Study 全部创建成功
    count := db.StudyCount()
    assert.Equal(t, 100, count)
}
```

### 2.4 属性索引测试

```go
func TestAttrIndexAND(t *testing.T) {
    idx := NewStudyIndex()
    
    // 创建测试数据
    // study_1: lab=PKU, paradigm=oddball
    // study_2: lab=PKU, paradigm=resting
    // study_3: lab=MIT, paradigm=oddball
    
    result := idx.FindStudies(map[string]string{
        "lab": "PKU",
        "paradigm": "oddball",
    })
    assert.Equal(t, []string{"study_1"}, result)
}

func TestAttrIndexEmptyResult(t *testing.T) {
    // 查询不存在的属性组合，应返回空切片而非 nil
}

func TestAttrIndexUpdate(t *testing.T) {
    // 属性更新后，旧 study_attrs 行应删除/替换，新条件应能命中
    // 见 pkg/meta/index_test.go TestIndexUpdateStudy
}
```

---

## 3. SSTable 存储引擎

### 3.1 测试目标

- 二进制布局严格符合规格（字节级正确）
- 写入后读取数据逐点一致
- 边界条件：空文件、单 Block、多 Block、超大 Block
- 内存映射正确性
- CRC 校验能检测 corruption

### 3.2 单元测试

```go
// sstable_test.go

func TestSSTableWriteReadRoundTrip(t *testing.T) {
    // 写入已知数据，读取后逐字节比对
    tmpDir := t.TempDir()
    path := filepath.Join(tmpDir, "test.edb")
    
    // 构造测试数据
    channels := []ChannelDef{{ChannelID: 0, Label: "EEG_F3", SampleRate: 512, DataType: ADC_RAW_INT16}}
    samples := []int16{100, 102, 101, 103, 105, 104, 106, 108}
    
    // 写入
    writer, _ := NewSSTableWriter(path, SSTableOptions{WindowDurationMs: 1000})
    writer.WriteChannelDirectory(channels)
    writer.WriteBlock(0, []ColumnChunk{{
        ChannelID: 0,
        DataType: ADC_RAW_INT16,
        Samples: samples,
    }})
    writer.Close()
    
    // 读取
    reader, _ := NewSSTableReader(path)
    chunk := reader.ReadChunk(0, 0)
    
    // 逐点验证
    assert.Equal(t, samples, chunk.Samples)
}

func TestSSTableEmptyStudy(t *testing.T) {
    // 零采样点的 Study 应生成合法的 SSTable（Header + Footer）
}

func TestSSTableMultipleBlocks(t *testing.T) {
    // 写入 10 个 Block，验证 Block Index 正确
    // 读取中间 Block，验证 Offset 定位正确
}

func TestSSTableMultiChannel(t *testing.T) {
    // 32 通道，不同采样率，验证 ChunkMaskBitmap
}

func TestSSTableCorruptionDetection(t *testing.T) {
    // 篡改文件中某个字节，读取时应报 CRC 错误
    tmpDir := t.TempDir()
    path := filepath.Join(tmpDir, "test.edb")
    
    // 写入合法文件...
    
    // 篡改第 100 字节
    data, _ := os.ReadFile(path)
    data[100] ^= 0xFF
    os.WriteFile(path, data, 0644)
    
    // 读取应报错
    _, err := NewSSTableReader(path)
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "crc mismatch")
}

func TestSSTableMmapAlignment(t *testing.T) {
    // 验证所有结构体按 8 字节对齐
    // 验证 mmap 后指针可直接 reinterpret cast
}
```

### 3.3 模糊测试（Fuzzing）

```go
// sstable_fuzz_test.go
func FuzzSSTableRoundTrip(f *testing.F) {
    // 种子输入
    f.Add(int16(100), int16(512), int(1000)) // sampleValue, sampleRate, numSamples
    
    f.Fuzz(func(t *testing.T, firstValue int16, sampleRate int16, numSamples int) {
        // 约束：numSamples 在合理范围
        if numSamples < 0 || numSamples > 100000 {
            return
        }
        if sampleRate <= 0 || sampleRate > 10000 {
            return
        }
        
        // 生成随机样本
        samples := make([]int16, numSamples)
        samples[0] = firstValue
        for i := 1; i < numSamples; i++ {
            samples[i] = firstValue + int16(rand.Intn(20)-10) // 随机 walk
        }
        
        // 写入 → 读取 → 比对
        // ...
    })
}
```

### 3.4 布局验证测试

```go
func TestSSTableLayoutSpecCompliance(t *testing.T) {
    // 验证每个字段的偏移量和大小严格符合 DESIGN.md
    // 使用 unsafe.Sizeof + unsafe.Offsetof 检查
    
    var header FileHeader
    assert.Equal(t, 64, int(unsafe.Sizeof(header)))
    assert.Equal(t, 0, int(unsafe.Offsetof(header.Magic)))
    assert.Equal(t, 4, int(unsafe.Offsetof(header.Version)))
    assert.Equal(t, 8, int(unsafe.Offsetof(header.MinTime)))
    // ... 逐字段验证
}
```

---

## 4. 压缩模块

### 4.1 测试目标

- 压缩/解压可逆（无损）
- 边界条件：全 0、全相同值、最大最小值、随机噪声
- 压缩率符合预期
- 解压性能达标

### 4.2 单元测试（基于测试向量）

```go
// compressor_test.go

func TestDeltaBitPackRoundTrip(t *testing.T) {
    tests := []struct {
        name string
        input []int16
    }{
        {"all_zeros", []int16{0, 0, 0, 0}},
        {"constant", []int16{100, 100, 100, 100}},
        {"small_delta", []int16{100, 102, 101, 103, 105}},
        {"large_delta", []int16{0, 32767, -32768, 100, -100}},
        {"random_walk", generateRandomWalk(10000)},
        {"real_eeg_like", loadTestVector("testdata/vectors/eeg_1ch_512hz_1s.raw")},
    }
    
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            compressed, err := DeltaBitPack(tt.input)
            require.NoError(t, err)
            
            output, err := DeltaBitUnpack(compressed, len(tt.input))
            require.NoError(t, err)
            
            assert.Equal(t, tt.input, output)
        })
    }
}

func TestGorillaRoundTrip(t *testing.T) {
    inputs := [][]float32{
        {10.5, 10.52, 10.51, 10.53},  // 缓变信号
        {0.0, 0.0, 0.0, 0.0},          // 全零
        {1.0, -1.0, 1.0, -1.0},        // 方波
        generateSineWave(1000, 10.0),  // 10Hz 正弦
    }
    
    for _, input := range inputs {
        compressed := GorillaCompress(input)
        output := GorillaDecompress(compressed, len(input))
        assert.InDeltaSlice(t, input, output, 1e-6) // float 精度容忍
    }
}
```

### 4.3 压缩率测试

```go
func TestCompressionRatio(t *testing.T) {
    // 加载真实 EEG 数据
    data := loadTestVector("testdata/edf/test_32ch_512hz_1h.edf")
    
    compressed := DeltaBitPack(data)
    ratio := float64(len(compressed)) / float64(len(data)*2) // int16 = 2 bytes
    
    t.Logf("Compression ratio: %.2fx (%.2f%% of original)", 
        1.0/ratio, ratio*100)
    
    // 验收标准：真实 EEG 数据压缩比 >= 5x
    assert.Less(t, ratio, 0.2, "Compression ratio should be at least 5x")
}
```

### 4.4 性能基准测试

```go
// compressor_bench_test.go

func BenchmarkDeltaBitPack(b *testing.B) {
    data := generateRandomWalk(1000000) // 1M 样本
    
    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        DeltaBitPack(data)
    }
}

func BenchmarkDeltaBitUnpack(b *testing.B) {
    data := generateRandomWalk(1000000)
    compressed, _ := DeltaBitPack(data)
    
    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        DeltaBitUnpack(compressed, len(data))
    }
}

// 验收标准：解压速度 > 1GB/s（单核）
// go test -bench=BenchmarkDeltaBit -benchmem
```

---

## 5. 索引模块

### 5.1 测试目标

- 索引构建正确性
- 查询结果精确（无漏报、无误报）
- Bloom Filter 假阳性率在可控范围
- 大规模数据下性能不衰减

### 5.2 Study 属性索引测试

```go
// study_index_test.go

func TestStudyIndexLargeScale(t *testing.T) {
    idx := NewStudyIndex()
    
    // 插入 10 万个 Study
    for i := 0; i < 100000; i++ {
        idx.IndexStudy(&Study{
            StudyID: fmt.Sprintf("study_%d", i),
            Attributes: StudyAttrs{
                Lab: fmt.Sprintf("lab_%d", i%10),
                Paradigm: fmt.Sprintf("paradigm_%d", i%5),
            },
        })
    }
    
    // 查询应毫秒级返回
    start := time.Now()
    result := idx.FindStudies(map[string]string{
        "lab": "lab_3",
        "paradigm": "paradigm_2",
    })
    elapsed := time.Since(start)
    
    // 期望约 2000 个结果（10万 / 10 / 5）
    assert.Len(t, result, 2000)
    assert.Less(t, elapsed, 10*time.Millisecond, "Index query should be fast")
}

func TestStudyIndexFalsePositive(t *testing.T) {
    // 验证不存在属性的查询返回空
    result := idx.FindStudies(map[string]string{
        "lab": "nonexistent",
    })
    assert.Empty(t, result)
}
```

### 5.3 SSTable 内部索引测试

```go
func TestBlockIndexBinarySearch(t *testing.T) {
    // 构建包含 1000 个 Block 的索引
    // 查询各种时间范围，验证返回正确的 Block 索引范围
}

func TestChannelIndexBounds(t *testing.T) {
    // 验证 ChannelIndex 的 FirstBlockIdx + NumBlocks 不越界
}
```

### 5.4 Bloom Filter 测试

```go
func TestBloomFilterNoFalseNegative(t *testing.T) {
    // Bloom Filter 绝不能漏报（保证正确性）
    bf := NewBloomFilter(1000, 0.01)
    bf.Add(1, time.Now())
    
    assert.True(t, bf.MaybeContains(1, time.Now()), 
        "Bloom filter must not have false negatives")
}

func TestBloomFilterFalsePositiveRate(t *testing.T) {
    // 测试假阳性率是否在设定范围内
    bf := NewBloomFilter(10000, 0.01) // 期望 1% 假阳性
    
    // 添加 5000 个元素
    for i := 0; i < 5000; i++ {
        bf.Add(uint16(i%64), time.Unix(int64(i), 0))
    }
    
    // 查询 5000 个未添加的元素
    falsePositives := 0
    for i := 5000; i < 10000; i++ {
        if bf.MaybeContains(uint16(i%64), time.Unix(int64(i), 0)) {
            falsePositives++
        }
    }
    
    rate := float64(falsePositives) / 5000.0
    assert.Less(t, rate, 0.015, "False positive rate should be < 1.5%")
}
```

---

## 6. 数据导入模块

### 6.1 测试目标

- EDF 文件正确解析（Header + Data Records + Annotations）
- 导入后数据逐点一致
- 异常文件优雅处理（不 panic）
- 导入进度可追踪

### 6.2 EDF 导入测试

```go
// edf_importer_test.go

func TestEDFImportRoundTrip(t *testing.T) {
    // 导入 EDF → 生成 Study → 导出回 EDF → 逐点比对
    importer := NewEDFImporter(db)
    
    study, err := importer.Import("testdata/edf/test_32ch_512hz_1h.edf", ImportOptions{
        StudyID: "roundtrip_test",
        Attributes: StudyAttrs{Lab: "Test"},
    })
    require.NoError(t, err)
    
    // 导出回 EDF
    exporter := NewEDFExporter(db)
    tmpFile := filepath.Join(t.TempDir(), "exported.edf")
    err = exporter.Export(study.StudyID, tmpFile)
    require.NoError(t, err)
    
    // 逐字节比对（或逐样本比对）
    original, _ := os.ReadFile("testdata/edf/test_32ch_512hz_1h.edf")
    exported, _ := os.ReadFile(tmpFile)
    
    // 注意：压缩后导出可能与原文件不完全一致（因重新编码）
    // 应比对解压后的采样值
    assert.Equal(t, parseEDFSamples(original), parseEDFSamples(exported))
}

func TestEDFImportWithAnnotations(t *testing.T) {
    // EDF+ 文件导入后，事件应正确存入 Event Block
    study, _ := importer.Import("testdata/edf/test_edfplus_annotations.edf", opts)
    
    events := db.QueryEvents(study.StudyID)
    assert.Greater(t, len(events), 0)
    assert.Equal(t, "Sleep stage N2", events[0].Code)
}

func TestEDFImportCorruptedFile(t *testing.T) {
    // 各种损坏文件应返回明确错误，不 panic
    corruptedFiles := []string{
        "testdata/edf/corrupted/bad_checksum.edf",
        "testdata/edf/corrupted/truncated.edf",
        "testdata/edf/corrupted/invalid_header.edf",
    }
    
    for _, path := range corruptedFiles {
        t.Run(filepath.Base(path), func(t *testing.T) {
            _, err := importer.Import(path, opts)
            assert.Error(t, err)
            assert.NotPanics(t, func() {
                importer.Import(path, opts)
            })
        })
    }
}

func TestEDFImportProgress(t *testing.T) {
    // 大文件导入应报告进度
    progressCh := make(chan ImportProgress, 100)
    opts := ImportOptions{ProgressCh: progressCh}
    
    go func() {
        importer.Import("testdata/edf/test_32ch_512hz_1h.edf", opts)
    }()
    
    var lastProgress float64
    for p := range progressCh {
        assert.GreaterOrEqual(t, p.Percent, lastProgress)
        lastProgress = p.Percent
    }
    assert.Equal(t, 100.0, lastProgress)
}
```

### 6.3 多格式导入一致性测试

```go
func TestMultiFormatImportConsistency(t *testing.T) {
    // 同一个数据的不同格式（EDF/FIF）导入后，
    // 查询结果应一致（允许 float 精度差异）
}
```

---

## 7. 查询引擎

### 7.1 测试目标

- 查询结果正确性
- 时间边界处理（开区间/闭区间）
- 多通道查询的合并顺序
- 降采样算法正确性
- 空结果处理

### 7.2 单元测试

```go
// query_test.go

func TestQuerySingleChannelTimeRange(t *testing.T) {
    // 准备已知数据：Study 包含 60 秒数据，512Hz
    db := prepareTestDBWithStudy(t, "query_test", 60, 512)
    
    // 查询第 10-20 秒
    result, err := db.Query(QueryRequest{
        StudyID: "query_test",
        Channels: []string{"EEG_F3"},
        TimeRange: TimeRange{
            Start: time.Unix(10, 0),
            End:   time.Unix(20, 0),
        },
    })
    require.NoError(t, err)
    
    // 期望 10 秒 × 512Hz = 5120 个样本
    assert.Len(t, result.Channels[0].Samples, 5120)
    
    // 验证第一个样本时间戳 = 10s
    assert.Equal(t, int64(10*1e6), result.Channels[0].Timestamps[0])
}

func TestQueryMultiChannel(t *testing.T) {
    // 查询 3 个通道，验证返回顺序与请求一致
    result, _ := db.Query(QueryRequest{
        Channels: []string{"EEG_F3", "EEG_F4", "EEG_Cz"},
    })
    
    assert.Len(t, result.Channels, 3)
    assert.Equal(t, "EEG_F3", result.Channels[0].Label)
    assert.Equal(t, "EEG_F4", result.Channels[1].Label)
    assert.Equal(t, "EEG_Cz", result.Channels[2].Label)
}

func TestQueryEmptyResult(t *testing.T) {
    // 查询不存在的时间范围，返回空结果而非错误
    result, err := db.Query(QueryRequest{
        StudyID: "query_test",
        TimeRange: TimeRange{
            Start: time.Now().Add(24 * time.Hour),
            End:   time.Now().Add(25 * time.Hour),
        },
    })
    require.NoError(t, err)
    assert.Empty(t, result.Channels)
}

func TestQueryDecimation(t *testing.T) {
    // 降采样 10 倍，验证结果长度和数值
    result, _ := db.Query(QueryRequest{
        Channels: []string{"EEG_F3"},
        TimeRange: tr,
        DecimationFactor: 10,
    })
    
    originalLen := 5120
    expectedLen := originalLen / 10
    assert.Len(t, result.Channels[0].Samples, expectedLen)
}

func TestQueryCrossStudyAggregation(t *testing.T) {
    // 跨 Study 聚合查询
    result, _ := db.AggregateQuery(AggQuery{
        AttrFilter: map[string]string{"paradigm": "oddball"},
        ChannelFilter: []string{"EEG_Cz"},
        TimeFilter: TimeRange{Duration: 500 * time.Millisecond},
    })
    
    // 验证返回了多个 Study 的数据
    assert.Greater(t, len(result.StudyIDs), 1)
}
```

### 7.3 查询计划测试

```go
func TestQueryPlanOptimization(t *testing.T) {
    // 验证查询引擎使用了索引而非全表扫描
    planner := NewQueryPlanner(db)
    plan := planner.Plan(QueryRequest{
        AttrFilter: map[string]string{"lab": "PKU"},
    })
    
    // 应使用 StudyIndex，不应扫描所有 SSTable
    assert.Equal(t, "IndexScan", plan.Nodes[0].Type)
    assert.NotEqual(t, "FullScan", plan.Nodes[0].Type)
}
```

---

## 8. WAL / MemTable

### 8.1 测试目标

- 写入 WAL 后崩溃可恢复
- MemTable 有序性
- Flush 后数据可读取
- 并发写入安全

### 8.2 测试方法

```go
// wal_test.go

func TestWALRecovery(t *testing.T) {
    dir := t.TempDir()
    
    // 创建 WAL，写入若干条记录
    wal := NewWAL(dir)
    wal.Write(StudyID: "s1", ChannelID: 0, Timestamp: 1000, Value: 123)
    wal.Write(StudyID: "s1", ChannelID: 0, Timestamp: 2000, Value: 124)
    wal.Sync()
    
    // 模拟崩溃：不关闭，直接重新打开
    wal2 := NewWAL(dir)
    recovered := wal2.Recover()
    
    // 验证数据恢复
    assert.Len(t, recovered, 2)
    assert.Equal(t, int64(1000), recovered[0].Timestamp)
    assert.Equal(t, int64(2000), recovered[1].Timestamp)
}
```

### 8.3 Phase 1 已覆盖（代码库）

| 层级 | 测试 | 说明 |
|------|------|------|
| `pkg/engine` | `TestWALWriteAndRecover`, `TestWALCheckpointAfterFlush`, `TestCheckpointAllowsNewWritesAfterFlush` | WAL 恢复与 checkpoint 后仍可写、序列号不重复 |
| `eegdb-storage/pkg/db` | `TestDBWALRecoveryOnReopen` | 用包内测试辅助跳过关闭 flush → 重开后从 WAL 恢复到 MemTable 并可查询 |
| `pkg/db` | `TestDBWriteSampleAndFlush`, `TestDBWriteSampleBatchAndFlush` | 单点/批量写入 → flush → 查询 |

以下为规划用示例（接口名可能与实现略有差异）：

```go
func TestMemTableFlush(t *testing.T) {
    mt := NewMemTable()
    
    // 写入 1000 条记录
    for i := 0; i < 1000; i++ {
        mt.Write(uint16(i%32), int64(i*1000), int16(i))
    }
    
    // Flush 为 SSTable
    sstable := mt.Flush("/tmp/test.edb")
    
    // 验证 SSTable 可读且数据一致
    reader := NewSSTableReader(sstable)
    // ...
}

func TestMemTableConcurrentWrite(t *testing.T) {
    mt := NewMemTable()
    
    var wg sync.WaitGroup
    for i := 0; i < 100; i++ {
        wg.Add(1)
        go func(id int) {
            defer wg.Done()
            for j := 0; j < 1000; j++ {
                mt.Write(uint16(id), int64(j), int16(j))
            }
        }(i)
    }
    wg.Wait()
    
    // 验证总记录数
    assert.Equal(t, 100000, mt.Count())
}
```

---

## 9. Compaction

### 9.1 测试目标

- 合并后数据逐点一致
- 删除重复/过期数据
- 压缩率提升
- 合并过程不影响读取

### 9.2 测试方法

```go
// compaction_test.go

func TestCompactionDataIntegrity(t *testing.T) {
    // 创建 L0 层多个 SSTable（有重叠时间范围）
    sstables := []*SSTableReader{
        createSSTableWithData(t, 0, 1000),
        createSSTableWithData(t, 500, 1500),  // 与第一个重叠
        createSSTableWithData(t, 1200, 2000), // 与第二个重叠
    }
    
    // 执行 Compaction
    compactor := NewCompactor()
    merged := compactor.Compact(sstables, Level1)
    
    // 验证合并后数据与原始数据逐点一致
    originalData := mergeAndSortOriginalData(sstables)
    mergedData := readAllData(merged)
    assert.Equal(t, originalData, mergedData)
}

func TestCompactionRemovesDuplicates(t *testing.T) {
    // 同 Study + 同通道 + 同时间戳的数据，保留最新值
}

func TestCompactionImprovesCompression(t *testing.T) {
    beforeSize := totalSize(sstables)
    afterSize := size(merged)
    
    // L1 压缩比应优于 L0
    assert.Less(t, afterSize, beforeSize*9/10)
}

func TestCompactionConcurrentRead(t *testing.T) {
    // Compaction 过程中，旧 SSTable 仍可读
    // 验证读写不冲突
}
```

---

## 10. API / 服务端

### 10.1 测试目标

- HTTP/gRPC API 正确性
- 输入校验（非法参数返回 400）
- 流式接口正确性
- 并发请求处理

### 10.2 测试方法

```go
// api_test.go

func TestHTTPQueryAPI(t *testing.T) {
    server := NewTestServer(t)
    defer server.Close()
    
    // 准备测试数据
    prepareTestStudy(server.DB, "api_test")
    
    resp, err := http.Get(server.URL + "/api/v1/query?study_id=api_test&channel=EEG_F3&start=0&end=10000")
    require.NoError(t, err)
    assert.Equal(t, 200, resp.StatusCode)
    
    var result QueryResponse
    json.NewDecoder(resp.Body).Decode(&result)
    assert.Len(t, result.Channels, 1)
}

func TestHTTPInvalidParams(t *testing.T) {
    // 缺少必需参数应返回 400
    resp, _ := http.Get(server.URL + "/api/v1/query?channel=EEG_F3")
    assert.Equal(t, 400, resp.StatusCode)
}

func TestGRPCStreamIngest(t *testing.T) {
    conn, _ := grpc.Dial(server.GRPCAddr)
    client := NewIngestClient(conn)
    
    stream, _ := client.StreamIngest(context.Background())
    
    // 发送 1000 个样本点
    for i := 0; i < 1000; i++ {
        stream.Send(&SamplePacket{
            StudyID:   "stream_test",
            ChannelID: 0,
            Timestamp: int64(i * 1000),
            Value:     int16(i),
        })
    }
    
    resp, err := stream.CloseAndRecv()
    require.NoError(t, err)
    assert.Equal(t, 1000, int(resp.SamplesReceived))
}

func TestAPIRateLimit(t *testing.T) {
    // 高频请求应触发限流
}
```

---

## 11. 集成测试

### 11.1 完整链路测试

```go
// integration_test.go

func TestFullPipeline(t *testing.T) {
    // 1. 创建 Study
    study, _ := db.CreateStudy(StudyDef{
        StudyID: "full_pipeline",
        Attributes: StudyAttrs{Lab: "PKU", Paradigm: "oddball"},
    })
    
    // 2. 导入 EDF
    importer := NewEDFImporter(db)
    importer.Import("testdata/edf/test_32ch_512hz_1h.edf", ImportOptions{
        StudyID: study.StudyID,
    })
    
    // 3. 属性检索找到 Study
    studies := db.FindStudies(map[string]string{"paradigm": "oddball"})
    assert.Contains(t, studies, "full_pipeline")
    
    // 4. 查询数据
    result, _ := db.Query(QueryRequest{
        StudyID:   study.StudyID,
        Channels:  []string{"EEG_F3", "EEG_F4"},
        TimeRange: TimeRange{Duration: 10 * time.Second},
    })
    assert.Len(t, result.Channels, 2)
    assert.Len(t, result.Channels[0].Samples, 5120)
    
    // 5. 导出回 EDF
    exporter := NewEDFExporter(db)
    tmpFile := filepath.Join(t.TempDir(), "exported.edf")
    exporter.Export(study.StudyID, tmpFile)
    
    // 6. 用第三方工具验证 EDF 合法性（可选）
    assert.True(t, isValidEDF(tmpFile))
}

func TestStreamingIngestAndQuery(t *testing.T) {
    // 实时写入 60 秒数据
    // 边写边查询已写入部分
    // 验证查询结果与写入数据一致
}
```

### 11.2 混沌测试（Chaos Testing）

```go
func TestChaosRandomKill(t *testing.T) {
    // 随机时刻 kill 进程，验证 WAL 恢复后数据不丢
    if os.Getenv("CHAOS_TEST") != "1" {
        t.Skip("Set CHAOS_TEST=1 to run")
    }
    
    // 启动后台写入
    // 随机 sleep 后 os.Exit(1)
    // 下次启动时验证数据完整性
}
```

---

## 12. 性能基准测试

### 12.1 写入性能

```go
// bench_test.go

func BenchmarkWriteThroughput(b *testing.B) {
    db := newTestDB(b)
    study, _ := db.CreateStudy(StudyDef{StudyID: "bench_write"})
    
    samples := generateRandomWalk(1000)
    
    b.ResetTimer()
    b.SetBytes(1000 * 2) // 1000 int16 samples
    
    for i := 0; i < b.N; i++ {
        db.WriteSamples(study.StudyID, 0, samples)
    }
    
    // 验收标准：单核 > 100MB/s 写入吞吐
    // go test -bench=BenchmarkWriteThroughput -benchmem
}

func BenchmarkSSTableFlush(b *testing.B) {
    mt := NewMemTable()
    
    // 填充 64MB MemTable
    for i := 0; i < 1000000; i++ {
        mt.Write(0, int64(i), int16(i))
    }
    
    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        mt.Flush(filepath.Join(b.TempDir(), fmt.Sprintf("flush_%d.edb", i)))
    }
}
```

### 12.2 查询性能

```go
func BenchmarkQueryRandomAccess(b *testing.B) {
    // 32ch, 512Hz, 24h 数据
    db := prepareLargeDB(b, 32, 512, 24*time.Hour)
    
    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        // 随机时间范围查询（模拟真实使用模式）
        start := rand.Int63n(24 * 3600 * 1000)
        db.Query(QueryRequest{
            StudyID: "large",
            Channels: []string{"EEG_F3"},
            TimeRange: TimeRange{
                Start: time.Unix(0, start*1e6),
                End:   time.Unix(0, (start+10000)*1e6), // 10s
            },
        })
    }
    
    // 验收标准：10秒范围查询 < 10ms（热数据）
}

func BenchmarkQuerySequentialScan(b *testing.B) {
    // 顺序扫描全量数据（模拟 AI 训练）
    db := prepareLargeDB(b, 32, 512, 24*time.Hour)
    
    b.ResetTimer()
    iter := db.NewChunkIterator("large", []string{"EEG_F3"}, 1000)
    count := 0
    for iter.Next() {
        count += len(iter.Current().Samples)
    }
    
    // 验收标准：顺序读取 > 500MB/s（单核，解压后）
}
```

### 12.3 压缩性能

```go
func BenchmarkCompressionRatio(b *testing.B) {
    data := loadRealEEGData("testdata/edf/test_32ch_512hz_1h.edf")
    
    compressed := DeltaBitPack(data)
    ratio := float64(len(data)*2) / float64(len(compressed))
    b.ReportMetric(ratio, "compression_ratio")
}
```

### 12.4 内存使用

```go
func TestMemoryUsage(t *testing.T) {
    // 验证 1000 个 Study 的内存占用
    // 使用 runtime.ReadMemStats 检查
    
    before := getMemStats()
    
    for i := 0; i < 1000; i++ {
        db.CreateStudy(StudyDef{StudyID: fmt.Sprintf("mem_%d", i)})
    }
    
    after := getMemStats()
    perStudy := (after.HeapAlloc - before.HeapAlloc) / 1000
    
    t.Logf("Memory per study: %d bytes", perStudy)
    assert.Less(t, perStudy, uint64(1024), "Should use < 1KB per study")
}
```

---

## 13. 数据完整性与容错测试

### 13.1 CRC 校验

```go
func TestCorruptedSSTableDetection(t *testing.T) {
    // 损坏文件每个可能的字节位置，验证都能被检测
    original := createValidSSTable(t)
    
    for i := 0; i < len(original); i++ {
        corrupted := clone(original)
        corrupted[i] ^= 0xFF
        
        err := ValidateSSTable(corrupted)
        assert.Error(t, err, "Byte %d corruption should be detected", i)
    }
}
```

### 13.2 断电恢复

```go
func TestPowerFailureRecovery(t *testing.T) {
    if testing.Short() {
        t.Skip("Skipping power failure test in short mode")
    }
    
    db := newTestDB(t)
    
    // 写入 10 万条记录，每 1000 条 Sync 一次
    for i := 0; i < 100; i++ {
        batch := generateBatch(1000)
        db.WriteBatch(batch)
        db.Sync()
    }
    
    // 模拟崩溃：不调用 db.Close()
    // 重新打开 DB
    db2 := reopenDB(t, db.Path())
    
    // 验证最后 Sync 点之后的数据可能丢失，但之前的数据完整
    count := db2.CountSamples()
    assert.GreaterOrEqual(t, count, 99000) // 至少 99 个 batch 保留
}
```

### 13.3 时钟回拨处理

```go
func TestClockRollback(t *testing.T) {
    // 设备时钟回拨（如 NTP 同步导致）
    // 数据仍应正确写入，时间戳不依赖于单调递增假设
}
```

---

## 14. CI/CD 测试流水线

```yaml
# .github/workflows/test.yml
name: Test

on: [push, pull_request]

jobs:
  unit-test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      
      - uses: actions/setup-go@v4
        with:
          go-version: '1.23'
      
      - name: Unit Tests
        run: go test -v -race -coverprofile=coverage.out ./...
      
      - name: Coverage
        run: go tool cover -func=coverage.out
        # 验收标准：覆盖率 > 80%

  benchmark:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      
      - name: Benchmarks
        run: go test -bench=. -benchmem ./... > benchmark.txt
      
      - name: Compare with main
        uses: benchmark-action/github-action-benchmark@v1
        with:
          tool: 'go'
          output-file-path: benchmark.txt
          github-token: ${{ secrets.GITHUB_TOKEN }}
          auto-push: true
          # 性能回归 > 10% 时告警

  integration-test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      
      - name: Integration Tests
        run: go test -v -tags=integration ./...   # 待 integration 包落地后启用
      
      - name: EDF Round-trip Test
        run: go test -v -run=TestEDFExportRoundTrip ./pkg/ingest/...

  fuzz-test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      
      - name: Fuzz SSTable (5 min)
        run: go test -fuzz=FuzzSSTable -fuzztime=5m ./engine/sstable/
      
      - name: Fuzz Compressor (5 min)
        run: go test -fuzz=FuzzCompressor -fuzztime=5m ./engine/compressor/
```

### 14.1 测试环境矩阵

| 环境 | Go 版本 | OS | 用途 |
|------|---------|-----|------|
| CI | 1.23 | Ubuntu 22.04 | 单元测试、覆盖率 |
| CI | 1.23 | macOS 13 | 平台测试 |
| CI | 1.23 | Windows 2022 | 平台测试 |
| Nightly | 1.23 | Ubuntu 22.04 | 模糊测试（1 小时） |
| Nightly | 1.23 | Ubuntu 22.04 | 基准测试对比 |
| Manual | - | 本地开发机 | 大文件性能测试 |

---

## 附录：测试 checklist

### 提交前必跑

```bash
# 1. 单元测试（含 race detector）
go test -race ./...

# 2. 覆盖率检查
go test -cover ./...

# 3. 核心模块（可按包筛选）
go test ./pkg/engine/... ./pkg/db/... ./pkg/meta/... ./pkg/sstable/... -count=1

# 4. EDF 导入/导出
go test ./pkg/ingest/... -count=1

# 5. HTTP API
go test ./pkg/api/... -count=1

# 6. 静态检查（若已配置）
golangci-lint run
```

### 发布前必跑

```bash
# 1. 全量模糊测试（30 分钟）
go test -fuzz=FuzzSSTable -fuzztime=30m ./engine/sstable/
go test -fuzz=FuzzCompressor -fuzztime=30m ./engine/compressor/

# 2. 大文件压力测试（100GB 数据）
go test -run=TestLargeFile -timeout=2h ./integration/...

# 3. 内存泄漏检测
go test -memprofile=mem.out ./...
go tool pprof -top mem.out

# 4. 性能回归对比
# 与上一版本 benchmark 结果对比，回归 > 5% 需审查
```
