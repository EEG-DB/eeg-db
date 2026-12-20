<a id="test-edf--bdf-fixtures"></a>

# 测试 EDF / BDF 测试数据 / Test EDF / BDF fixtures

生成文件( 需要 CGO + gcc) :

Generate files (requires CGO + gcc):

```bash
cd /path/to/EEGDB
CGO_ENABLED=1 go run ./tests/gentestfixtures
```

<a id="sampleedf--samplebdf"></a>

## 样本.edf/样本.bdf / sample.edf / sample.bdf

| 参数<br>Parameters | 值<br>Value |
|------|-----|
| 导联数<br>LINKS | 4（CH1–CH4） |
| 采样率<br>Sample Rate | 200 Hz |
| 时长<br>Length | 60 s（1 min） |
| 波形<br>Wave | 10 Hz 正弦，峰值 **100 µV**<br>10 Hz sine, peak **100 μV** |
| 物理量程<br>Physical quantum range | -500 … +500 µV |
| 数据记录<br>Data records | 1 s/record × 60个记录 × 200个样本/记录<br>1 s/record × 60 records × 200 samples/record |

`sample.edf`：EDF+，16-bit digital 头 `sample.bdf`：BDF+，24-bit digital 头（波形相同）

`sample.edf`: EDF+, 16-bit digital head `sample.bdf`: BDF+, 24-bit digital head (same wave shape)

`sample_misnamed.edf`：内容为 BDF+、扩展名为 `.edf`（10 s，用于测格式识别）

`sample_misnamed.edf`: The content is BDF+, extended by the name `.edf` (10 s for format recognition)

<a id="导入和导出"></a>

## 导入和导出 / Import and Export

服务端 [快速开始](../README.md#快速开始) 演示如何上传合成 EDF 并查询 Study ID。[API 示例](../docs/API.md#查询已上传的-edf) 提供经过认证的通道查询，并说明如何用客户端下载 EDF。

The service 's [快速开始](../README.md#快速开始) shows how to upload EDF and query Study ID. [API 示例](../docs/API.md#查询已上传的-edf) provides a certified channel query and explains how to download EDF from the client.

端到端测试还使用合成 FIF。`sample.fif` 与 `sample_eeg.fif` 内容相同，包含 4 个 256 Hz 通道、5 秒固定种子的随机样本和两个事件标注。生成命令在 [Python 客户端的脚本](https://github.com/EEG-DB/eegdb_client_py/blob/main/scripts/gen_fif_fixture.py) 中，从服务端仓库根目录运行时可指定输出路径：

The end-to-end test also uses synthetic FIF. `sample.fif` is the same as `sample_eeg.fif` and contains 4 256 Hz channels, a random sample of 5 seconds fixed seed and two event labels. The generation command in [Python 客户端的脚本](https://github.com/EEG-DB/eegdb_client_py/blob/main/scripts/gen_fif_fixture.py) specifies an output path when running from service-level repository root directory:

```bash
python ../eegdb_client_py/scripts/gen_fif_fixture.py -o tests/testdata/sample_eeg.fif
```
