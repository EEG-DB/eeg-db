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
GET /api/v1/studies/{study_id}/quality
GET /api/v1/studies/{study_id}/quality?channel=0&idx_start=0&idx_end=1024
```

Create a manual annotation:

```bash
POST /api/v1/studies/{study_id}/quality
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
POST /api/v1/studies/{study_id}/quality/scan
```

The first detector version marks:

- `flatline`
- `saturation`
- `high_amplitude`
- `spike`
- `bad_channel`

## Query Integration

Plain int16 channel reads can include overlapping quality annotations:

```bash
GET /api/v1/studies/{study_id}/channels/0/data?idx_start=0&idx_end=1024&include_quality_marks=1
```

Reads can also reject ranges that overlap disallowed quality annotations:

```bash
GET /api/v1/studies/{study_id}/channels/0/data?idx_start=0&idx_end=1024&quality_filter=exclude_unusable
```

Supported `quality_filter` values:

- `all`: default, ignore quality metadata
- `clean`: reject annotations with severity above `info`
- `exclude_bad`: reject `bad` and `unusable`
- `exclude_unusable`: reject only `unusable`

The API rejects overlapping ranges with HTTP `409 Conflict` and returns the
blocking annotations instead of silently removing samples and changing alignment.
