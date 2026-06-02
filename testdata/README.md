# Test EDF / BDF fixtures

Generate files (requires CGO + gcc):

```bash
cd /path/to/EEGDB
CGO_ENABLED=1 go run ./cmd/gentestfixtures
```

## sample.edf / sample.bdf

| 参数 | 值 |
|------|-----|
| 导联数 | 4（CH1–CH4） |
| 采样率 | 200 Hz |
| 时长 | 60 s（1 min） |
| 波形 | 10 Hz 正弦，峰值 **100 µV** |
| 物理量程 | -500 … +500 µV |
| 数据记录 | 1 s/record × 60 records × 200 samples/record |

`sample.edf`：EDF+，16-bit digital 头  
`sample.bdf`：BDF+，24-bit digital 头（波形相同）

`sample_misnamed.edf`：内容为 BDF+、扩展名为 `.edf`（10 s，用于测格式识别）

## 导入

```bash
curl -X POST http://localhost:8080/api/v1/import/edf \
  -F "file=@testdata/sample.edf" \
  -F "lab=demo"

curl -X POST http://localhost:8080/api/v1/import/edf \
  -F "file=@testdata/sample.bdf" \
  -F "lab=demo"
```

## 导出

```bash
STUDY_ID=<study_id>
curl -X POST "http://localhost:8080/api/v1/studies/${STUDY_ID}/export" \
  -H 'accept: application/octet-stream' \
  -o /tmp/exported.bin
```
