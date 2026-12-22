# 文件与信号查重 / Duplicate files and signals

在同一数据库中，可以分别检查哪些 Study 来自同一份文件，以及哪些 Study 的现有信号完全相同。结果只供核对，不会合并记录、判定人员身份或删除数据。即使信号完全一致，事件和标注也可能不同。

## HTTP 请求

调用者需要目标数据库的读取权限。下例中的 ID 请换成库内真实的 Study ID。

```http
POST /api/v1/databases/default/duplicates/check HTTP/1.1
Authorization: Bearer <access_token>
Content-Type: application/json

{"study_ids":["a","b","c"],"mode":"both"}
```

每次请求指定 1 至 32 个不重复的 ID，请求体最多 8 KiB。可选的 `mode` 有三种取值。

| 模式 / Mode | 比较依据 / Comparison | 适用情况 / Usage |
| --- | --- | --- |
| `file` | 来源记录中的 SHA-256 / Source digest | 快速筛查重复导入，不读波形 |
| `signal` | 通道、标定、分段索引与样本 / Channels, calibration, spans and samples | 查找文件头不同、信号相同的记录 |
| `both`（默认） | 分别执行上述两项 / Both checks | 找出同源文件导入后波形又有改动的情况 |

返回的 `fingerprints` 按请求顺序列出每个 `study_id`、读取的 `samples` 数量及可用的 `source_sha256`、`signal_sha256`。仅检查文件时 `samples` 为 0。响应还包含 `mode`、`fingerprint_version`、`file_duplicates` 和 `signal_duplicates`。每组重复项包含 `sha256` 和至少两个 `study_ids`。只按指定的 ID 比较，单个 ID 可用于获取摘要。

源文件摘要可以由导入方提供，服务端不会在查重时重新打开原文件。未提供摘要、摘要格式无效时省略该字段，该记录不参加文件分组。样本总数为零时不参加信号分组。两组都为空也可能是缺少可比较的摘要。

服务端检查传输令牌，读期间检测到变更时返回 409。找不到记录返回 404。若整批原始样本总数超出 `query.max_read_samples`，返回 413，配置为 0 时不限。请求还受并发限制和超时约束。可按较小批次读取后合并同版本摘要。多次请求之间不保证共同快照。

## 信号摘要 eegdb-signal-v1

按通道 ID 升序和每个通道自己的样本索引读取可见值，包含尚未刷盘的写入。每次最多读取 65536 点。缺口保留原始位置，既不插值也不填零。文件路径、Study 名称、人员信息、绝对时间原点、事件、质量标注和压缩方式均不参与摘要。裁剪、重新采样、通道重命名或重新标定后的记录可能不匹配。

SHA-256 输入采用小端编码，无填充。字符串为 uint64 字节数和对应 UTF-8 字节。

1. 写入版本字符串 `eegdb-signal-v1` 和 uint64 通道数。
2. 对每个通道写入标签、类型和单位字符串，然后依次写入通道 ID（uint16）、数据类型（uint8）、采样率与物理上下限（float64，先下限再上限）、数字下限及上限（int32）和连续区间数（uint64）。采用原始标定端点，省略由端点推导的 scale 和 offset。
3. 按升序写入合并相邻区间后的每段起止索引（两个 uint64，左闭右开），随即写入该段原始样本。INT24 用符号扩展的 int32，其余类型用原始位宽。分块读取不引入额外分隔符。

## English

The read-only request above compares 1–32 distinct study IDs in one database (8 KiB maximum). `file` groups valid declared SHA-256 digests without opening files. `signal` hashes visible samples including unflushed writes. `both` returns both groups. Ordered fingerprints include sample counts. Missing file digests and empty signals are excluded from the respective groups. Matching signals can differ in events and annotations. No records are merged or deleted.

A source change during reading returns 409, unknown studies return 404 and exceeding `query.max_read_samples` returns 413. Smaller requests do not share a snapshot. Compare only matching fingerprint versions.

### eegdb-signal-v1

Use little-endian fields without padding and prefix UTF-8 strings with uint64 byte lengths. Write the version string and uint64 channel count. In ascending channel ID order write label, type, unit, uint16 ID, uint8 data type, float64 sample rate and physical bounds, int32 digital bounds and uint64 merged span count. For each span write its two uint64 half-open endpoints and raw values (sign-extended int32 for INT24). Reads of up to 65,536 samples add no separators. Gaps retain their positions. The fingerprint excludes origin, identity, paths, study names, events, quality marks and compression. Cropping or recalibration can change a match.
