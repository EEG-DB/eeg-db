# EEGDB

A specialized time-series database for EEG (electroencephalography) data.

## Features (P0)

- **Study-centric data model**: Each EEG recording is a Study with searchable attributes
- **SSTable storage engine**: Log-structured merge tree optimized for dense time-series
- **EDF/BDF import/export**: Via [go-edflib](https://github.com/eegdb/go-edflib) (EDF, EDF+, BDF, BDF+, annotations)
- **Full compression stack**: Delta+BitPack / predictive Rice / multi-channel Rice / Gorilla / DOD+Simple8b / event dictionary + LZ4 or Zstd block codec (tiered: import=best, flush=LZ4, compact=Zstd)
- **Strong time alignment**: Fixed-duration blocks with implicit timestamps
- **Attribute indexing**: Fast lookup of studies by lab, paradigm, device, etc.

## Quick Start

### Build

Requires **gcc** and **CGO** (`CGO_ENABLED=1`) for the [go-edflib](https://github.com/eegdb/go-edflib) module (pulled via `go mod`).

WavPack decode also needs C headers under `pkg/compress/wavpacknative/vendor/` (gitignored). Fresh clones: `make vendor-wavpack` (or `make build`, which runs it automatically).

```bash
make build          # vendor-wavpack + swag + compile → bin/eegdb
make swagger        # 仅重新生成 Swagger（docs/swagger.json 等）
go run ./cmd/compare-compression /path/to/recording.edf

# 或一键脚本
./scripts/eegdb.sh build
./scripts/eegdb.sh package          # 生成 dist/eegdb-*.tar.gz
./scripts/eegdb.sh run server       # HTTP :8080 + TCP :8081
./bin/eegdb -config eegdb.yaml -check  # 只读完整性检查
```

`make build` 会通过 `go run github.com/swaggo/swag/cmd/swag@v1.16.6 init ...` 生成文档，**无需**单独安装 `swag` 命令。注解写在 `pkg/api/handlers.go` 与 `cmd/eegdb/main.go`。

详见 `./scripts/eegdb.sh help`。后续路线图见 `PHASE3.md`。

**macOS 说明**：系统自带 Bash 3.2；`eegdb.sh` 已兼容。TCP 默认 **8081**（避免 ClashX 等占用 9090）。

### Configuration

Copy `config.example.yaml` to `eegdb.yaml` and start the server:

```bash
cp config.example.yaml eegdb.yaml
./bin/eegdb -config eegdb.yaml -server -server-tcp
```

All settings (ports, data directory, logging, etc.) come from the YAML file. One-shot import/query disable background flush, GC, and compaction regardless of config.

Default ports: HTTP **8080**, TCP **8081** (`server.tcp_port` in YAML).

| Section | Keys |
|---------|------|
| `server` | `http_port`, `tcp_port`, `read_timeout`, `write_timeout`, `allowed_ips` |
| `storage` | `data_dir`, `memtable_size`, `block_duration_ms`, `flush_interval`, `compaction_interval` |
| `query` | `max_samples`, `max_concurrent`, `timeout` |
| `gc` | `interval`, `grace_period` |
| `cluster` | `snowflake_node_id` |
| `logging` | `level`, `format`, `perf_enabled`, `perf_verbose`, `slow_threshold_ms` |

Runtime tuning via `GET/PUT /api/v1/admin/logging` (overrides `logging` in YAML until restart).
Prometheus-compatible metrics are exposed at `GET /metrics`.
Read-only integrity checks are available via CLI `-check` or `GET /api/v1/admin/check`.

### Import EDF

```bash
# Study ID 由服务端分配（snowflake），导入完成后打印
./bin/eegdb -config eegdb.yaml -import-edf /path/to/recording.edf

# HTTP：POST /api/v1/import/edf -F "file=@recording.edf"
```

### Query Data

```bash
./bin/eegdb -config eegdb.yaml -query -study subject_001_baseline -channel "EEG F3-C3"
```

### Operations

```bash
# Read-only integrity check
./bin/eegdb -config eegdb.yaml -check

# Create a checked directory backup: backup-dir/manifest.json + backup-dir/data/...
./bin/eegdb -config eegdb.yaml -backup ./backup-20260701

# Restore into storage.data_dir from eegdb.yaml. The target directory must be empty.
./bin/eegdb -config restored.yaml -restore-backup ./backup-20260701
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

    // Create a study (ID assigned by server)
    study := &common.Study{
        Attributes: common.StudyAttrs{
            Lab: "PKU",
            Paradigm: "oddball",
        },
    }
    d.CreateStudy(study)

    // Import EDF (ID also server-assigned)
    imported, _ := d.ImportEDF("/path/to/file.edf", study.Attributes)

    // Query channel data
    samples, _ := d.QueryChannel(imported.StudyID, 0)
}
```

## Architecture

```
Study (with Attributes)
    └── SSTable Files (.edb)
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
