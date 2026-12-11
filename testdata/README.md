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

## 导入和导出

服务端 [快速开始](../README.md#快速开始) 演示如何上传合成 EDF 并查询 Study ID。[API 示例](../docs/API.md#查询已上传的-edf) 提供经过认证的通道查询，并说明如何用客户端下载 EDF。

端到端测试还使用合成 FIF。`sample.fif` 与 `sample_eeg.fif` 内容相同，包含 4 个 256 Hz 通道、5 秒固定种子的随机样本和两个事件标注。生成命令在 [Python 客户端的脚本](https://github.com/eegdb/eegdb_client_py/blob/main/scripts/gen_fif_fixture.py) 中，从服务端仓库根目录运行时可指定输出路径：

```bash
python ../eegdb_client_py/scripts/gen_fif_fixture.py -o testdata/sample_eeg.fif
```
