# 压缩分批读取

[文档目录](../../../README.md#文档目录) · [查询信号窗口](README.md) · [English](../../en/query-data/compressed-read.md)

使用 `ReadCompressedBatchRequest`，沿用[分页边界](batch-read.md)，设置 `payload_version=1` 和 `block_codec`。服务器重新编码请求窗口。

```mermaid
flowchart LR
    Storage --> Window --> Codec --> TCP --> Decoder --> Spans
```

核对响应版本。非空页按 `compression_algorithm`、`data_type`、`sample_count` 解码 `compressed_data`。策略名不能替代返回的算法号。字节长度取载荷实际长度。核对解码点数，再按 `spans` 还原位置。

[Codec 解码说明](https://github.com/EEG-DB/eegdb-codec)
