# EEGDB Quality Layer

EEGDB keeps raw EEG samples immutable. Bad leads, dirty segments, and review
decisions are stored as quality annotations attached to a study, optional
channel, and sample/time range.

## Data Model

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
`detector_options` in the scan response. Invalid ranges, such as ratios outside
`0..1` or bad thresholds below warning thresholds, are rejected with HTTP `400`.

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
