# 合成测试文件 / Synthetic fixtures

在仓库根目录运行 `make test-fixtures` 生成以下文件。可在 Studio 中导入，核对采样类型、通道数和时长。TCP 字节验证使用独立的[协议样本](tcp_protobuf_v1/README.md)。

| 文件 / File | 内容 / Content |
| --- | --- |
| `sample.edf` | EDF+, INT16, 4 × 200 Hz, 60 s |
| `sample.bdf` | BDF+, INT24, 4 × 200 Hz, 60 s |
| `sample_misnamed.edf` | BDF+, 10 s, 扩展名与内容不符 / mismatched extension |

## English

Run `make test-fixtures` at the repository root. Import the generated recordings in Studio to check channel counts, duration and sample type. TCP framing has separate byte fixtures.
