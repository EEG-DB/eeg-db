# EDF Compression Benchmark

Date: 2026-07-01

## Input

- Source file: `/mnt/d/psg.edf`
- Source format: Biosig/Biosemi EDF/BDF data
- Source size: `513,318,766 bytes` (`513.32 MB`)
- Import block duration: `10000 ms`
- Output directory: `/tmp/eegdb-compression-psg`

## Command

```bash
GOCACHE=/tmp/eegdb-gocache go run ./cmd/compare-compression \
  -block-ms 10000 \
  -keep \
  -tmp /tmp/eegdb-compression-psg \
  /mnt/d/psg.edf
```

## Results

| Mode | EDB size | EDB/source | Payload/raw | Import time | Notes |
|---|---:|---:|---:|---:|---|
| `best` | `155.97 MB` | `30.39%` | `30.10%` | `~6m15s` | Best compression ratio, much slower import |
| `zstd` | `173.54 MB` | `33.81%` | `33.55%` | `60.15s` | Best practical default for this file |
| `flac` | `178.91 MB` | `34.85%` | `34.61%` | `67.15s` | Close to zstd, slower and larger |
| `lz4` | `183.66 MB` | `35.78%` | `35.54%` | `38.55s` | Fastest import among completed fixed codecs |
| `wavpack` | `239.85 MB` | `46.72%` | `46.58%` | `61.82s` | Weak compression on this PSG file |

## Best Mode Details

`best` produced `/tmp/eegdb-compression-psg/best/compression-bench.edb`.

- File size: `155,968,625 bytes`
- Blocks: `3670`
- Channels: `23`
- Samples per channel: `9,173,500`
- Payload bytes: `153,255,298`
- Declared uncompressed bytes: `509,129,250`
- Non-payload overhead: `2,713,327 bytes` (`1.7%` of file)

Algorithm distribution:

| Algorithm | Chunks |
|---|---:|
| `rice` (`0x17`) | `54,479` |
| `zstd` (`0x11`) | `17,740` |
| `frame-bitpack` (`0x05`) | `6,099` |
| `flac` (`0x12`) | `5,034` |
| `lz4` (`0x10`) | `557` |
| `delta` (`0x01`) | `501` |

## Takeaways

- Use `best` when storage size matters more than import time. It compressed this EDF to about `30.39%` of the original file size.
- Use `zstd` as the practical default when import speed matters. It was only `17.57 MB` larger than `best`, while finishing much faster.
- Avoid `wavpack` for this kind of PSG input unless later datasets show a different pattern.
