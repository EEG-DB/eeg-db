# EEGDB Quality Layer

EEGDB keeps raw EEG samples immutable. Bad leads, dirty segments, and review
decisions are stored as quality annotations attached to a study, optional
channel, and sample/time range.

EEGDB 不修改原始 EEG 采样。坏导、伪迹区间和人工复核结果以质量标注形式保存，并关联 Study、可选通道以及样本或时间范围。

## Data Model

### 中文说明

详细标注存放在 `quality_annotations`，Study/通道级汇总存放在 `quality_summaries`。标注包含范围、问题类型、严重程度、来源、算法版本和检测指标。`channel_id` 为空时表示 Study 全局范围。

Quality annotations are stored in SQLite metadata tables:

- `quality_annotations`: detailed annotation rows.
- `quality_summaries`: study-level and channel-level rollups.

Important fields:

- `study_id`
- `channel_id`, nullable for study-level/global dirty ranges
- `start_index`, `end_index`
- `start_time_us`, `end_time_us`
- `type`, such as `flatline`, `saturation`, `spike`, `bad_channel`
- `severity`: `info`, `warning`, `bad`, `unusable`
- `source`: `auto`, `manual`, `imported`
- `algorithm`, `algorithm_version`
- `metrics_json`

## HTTP API

### 中文说明

质量 API 支持查询标注、添加人工标注、同步或异步运行自动检测，以及按 Study、通道和固定窗口计算质量分数。异步扫描由数据库级 AdminJob 管理，可查询或取消。

检测器目前覆盖 flatline、saturation、high amplitude、spike、工频噪声、高频噪声、眨眼和 bad channel。未提供的参数会填充默认值；非法阈值返回 HTTP 400。

List quality annotations and summaries:

```bash
GET /api/v1/databases/{database}/studies/{study_id}/quality
GET /api/v1/databases/{database}/studies/{study_id}/quality?channel=0&idx_start=0&idx_end=1024
```

Create a manual annotation:

```bash
POST /api/v1/databases/{database}/studies/{study_id}/quality
Content-Type: application/json

{
  "channel_id": 0,
  "start_index": 1024,
  "end_index": 2048,
  "type": "flatline",
  "severity": "unusable",
  "confidence": 1,
  "metrics": {"variance": 0}
}
```

Run the built-in conservative int16 detector:

```bash
POST /api/v1/databases/{database}/studies/{study_id}/quality/scan
Content-Type: application/json

{
  "window_samples": 512,
  "flatline_min_samples": 128,
  "line_frequency": 50,
  "line_noise_warn_ratio": 3,
  "line_noise_bad_ratio": 6,
  "high_freq_min_hz": 30,
  "high_freq_max_hz": 100,
  "blink_amplitude_uv": 150,
  "blink_channels": ["Fp1", "Fp2", "Fpz"]
}
```

Run the same scan asynchronously:

```bash
POST /api/v1/databases/{database}/studies/{study_id}/quality/scan?async=1
POST /api/v1/databases/{database}/admin/jobs

{
  "type": "quality_scan",
  "study_id": "STUDY_ID",
  "detector_options": {"window_samples": 512}
}
```

Omitted detector options are filled from the current defaults and returned as
`detector_options` in the scan response. Bounded coverage ratios such as
`saturation_ratio` and `bad_channel_ratio` must be within `0..1`; spectral
power ratios must be non-negative. Bad thresholds below their warning
thresholds are rejected with HTTP `400`.

The detector marks:

- `flatline`
- `saturation`
- `high_amplitude`
- `spike`
- `line_noise`
- `high_frequency_noise`
- `eye_blink`
- `bad_channel`

Compute quality scores at different scopes:

```bash
GET /api/v1/databases/{database}/studies/{study_id}/quality/score
GET /api/v1/databases/{database}/studies/{study_id}/quality/score?channel=0&idx_start=0&idx_end=1024
GET /api/v1/databases/{database}/studies/{study_id}/quality/scores?channels=0,1&idx_start=0&idx_end=4096&range_samples=1024
```

`/quality/score` returns one score for the requested study/channel/range.
`/quality/scores` returns:

- `study`: the study-level score for the requested range
- `channels`: one score per requested channel
- `ranges`: optional fixed-window channel scores when `range_samples` is set

`range_step` defaults to `range_samples`; set it explicitly for overlapping or
sparser range scoring.

## Query Integration

### 中文说明

普通 int16 通道查询可以附带重叠质量标注，也可以用 `quality_filter` 拒绝包含指定严重程度问题的窗口。过滤失败返回 HTTP 409 和阻塞标注，不会静默删掉样本，因此多通道和时间对齐保持不变。

Plain int16 channel reads can include overlapping quality annotations:

```bash
GET /api/v1/databases/{database}/studies/{study_id}/channels/0/data?idx_start=0&idx_end=1024&include_quality_marks=1
```

Reads can also reject ranges that overlap disallowed quality annotations:

```bash
GET /api/v1/databases/{database}/studies/{study_id}/channels/0/data?idx_start=0&idx_end=1024&quality_filter=exclude_unusable
```

Supported `quality_filter` values:

- `all`: default, ignore quality metadata
- `clean`: reject annotations with severity above `info`
- `exclude_bad`: reject `bad` and `unusable`
- `exclude_unusable`: reject only `unusable`

The API rejects overlapping ranges with HTTP `409 Conflict` and returns the
blocking annotations instead of silently removing samples and changing alignment.
