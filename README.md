# EEGDB

A specialized time-series database for EEG (electroencephalography) data.

## Features (P0)

- **Study-centric data model**: Each EEG recording is a Study with searchable attributes
- **SSTable storage engine**: Log-structured merge tree optimized for dense time-series
- **EDF import/export**: Native support for European Data Format
- **Delta+BitPack compression**: 5-10x compression for typical EEG data
- **Strong time alignment**: Fixed-duration blocks with implicit timestamps
- **Attribute indexing**: Fast lookup of studies by lab, paradigm, device, etc.

## Quick Start

### Build

```bash
make build
# 或一键脚本（编译 / 打包 / 运行）
./scripts/eegdb.sh build
./scripts/eegdb.sh package          # 生成 dist/eegdb-*.tar.gz
./scripts/eegdb.sh run server       # HTTP API，默认 :8080
```

详见 `./scripts/eegdb.sh help`。

### Import EDF

```bash
./bin/eegdb -import-edf /path/to/recording.edf -study subject_001_baseline
```

### Query Data

```bash
./bin/eegdb -query -study subject_001_baseline -channel "EEG F3-C3"
```

### Use as Library

```go
package main

import (
    "log"
    "github.com/eegdb/eegdb/pkg/common"
    "github.com/eegdb/eegdb/pkg/db"
)

func main() {
    d, err := db.Open(db.DefaultOptions())
    if err != nil {
        log.Fatal(err)
    }
    defer d.Close()

    // Create a study
    study := &common.Study{
        StudyID: "test_001",
        Attributes: common.StudyAttrs{
            Lab: "PKU",
            Paradigm: "oddball",
        },
    }
    d.CreateStudy(study)

    // Import EDF
    d.ImportEDF("/path/to/file.edf", "test_001", study.Attributes)

    // Query channel data
    samples, _ := d.QueryChannel("test_001", 0)
}
```

## Architecture

```
Study (with Attributes)
    └── SSTable Files (.eegs)
            ├── File Header (64B)
            ├── Channel Directory (256B × N channels)
            ├── Data Blocks (1-second windows)
            │       └── Column Chunks (per-channel, compressed)
            ├── Block Index
            ├── Channel Index
            └── File Footer (32B)
```

## Project Structure

```
eegdb/
├── cmd/eegdb/          CLI entry point
├── pkg/
│   ├── common/         Types, constants, helpers
│   ├── compress/       Compression algorithms (Delta+BitPack)
│   ├── sstable/        SSTable read/write
│   ├── engine/         WAL, MemTable
│   ├── meta/           Study storage and index
│   ├── ingest/         EDF/FIF/CDT importers
│   └── db/             Top-level database API
├── DESIGN.md           Architecture design document
├── TESTING.md          Testing strategy
└── Makefile
```

## Testing

```bash
# Unit tests
make test

# With race detector
make test-race

# Benchmarks
make bench

# Coverage
make coverage
```

## Design Documents

- [DESIGN.md](DESIGN.md) - Full architecture specification
- [TESTING.md](TESTING.md) - Testing strategy and module-level test plans
