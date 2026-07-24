# EEGDB EEG-Native Roadmap

This plan keeps format parsing in `python_client` and keeps the Go server focused
on durable storage, semantic events, quality metadata, and query-time EEG
analysis.

## Boundary

- Go server: Study metadata, samples, event schema, event indexes, epoch/PSD
  queries, quality detection, retention, audit, backup, and storage operations.
- `python_client`: File readers and dataset adapters for BrainVision, FIF, XDF,
  EEGLAB, BIDS EEG, and other ecosystem formats.
- Transport: high-throughput samples over TCP; normalized metadata and events
  over HTTP or TCP JSON event batches.

## Phase 1: Standard Event Schema

Implement and stabilize the shared event model:

- `stimulus`: presented visual, auditory, tactile, or other experimental input.
- `response`: subject action such as button press, click, speech, or choice.
- `artifact`: bad or contaminated signal interval.
- `marker`: generic synchronization or workflow marker.

Server work:

- Validate event type, code, duration, confidence, trial id, source, and
  free-form attributes.
- Index events by time, code, type, trial id, source, and channel.
- Add HTTP batch event write and query filters.
- Add TCP JSON event write/read for full-schema events while keeping the legacy
  binary event format compatible.

Python work:

- Normalize events from source readers to the server schema.
- Use `source` values such as `edf`, `brainvision`, `fif`, `xdf`, `bids`, `manual`,
  or `auto_detector`.

## Phase 2: Trial and Epoch Query

Server work:

- Add trial helpers that group `marker`, `stimulus`, `response`, and `artifact`
  events through `trial_id`.
- Add epoch query around event selectors, for example:
  `/api/v1/studies/{study_id}/epochs?type=stimulus&code=target&pre_ms=200&post_ms=800`.
- Support multi-channel epoch reads, physical value conversion, references, and
  artifact-aware reject/mark behavior.
- Add ERP aggregation for mean/count first, then standard deviation and SEM.

Python work:

- Add `EEGDBEpochs` helper and MNE `EpochsArray` conversion.

## Phase 3: PSD and Band Power

Server work:

- Add Welch PSD query for channel and multi-channel ranges.
- Add default EEG bands: delta, theta, alpha, beta, and gamma.
- Return frequencies, power, band power, sample rate, and window parameters.

Python work:

- Add plotting helpers for PSD and band power summaries.

## Phase 4: Quality Detection

Server work:

- Detect sample-rate drift during realtime upload.
- Detect flatline, low/high variance, saturation, jumps, and powerline noise.
- Write detected bad intervals as `artifact` events with `source=auto_detector`.
- Expose study-level, channel-level, and range-level quality reports.

Python work:

- Surface quality summaries during upload and in notebook helpers.

## Phase 5: Python Reader Adapters

Implement readers in `python_client` and upload normalized output:

- BrainVision: `.vhdr`, `.vmrk`, `.eeg`.
- FIF/MNE.
- XDF/LSL.
- EEGLAB: `.set`, `.fdt`.
- BIDS EEG via MNE-BIDS.

Each adapter should map to:

- `StudyAttrs`
- channel definitions
- source file metadata
- continuous sample batches
- standard events and annotations

## Phase 6: BIDS Dataset Workflow

Python work:

- Import BIDS datasets by subject, session, task, acquisition, and run.
- Map `participants.tsv`, sidecar JSON, and `*_events.tsv` into EEGDB metadata
  and events.
- Add resumable import checkpoints.
- Export selected studies back to BIDS layout.

Server work:

- Keep BIDS fields as metadata and attributes; do not parse BIDS directories in
  Go.

## MVP Order

1. Standard event schema.
2. HTTP and TCP JSON event batch write.
3. Event query filters by type, trial id, source, code, channel, and time.
4. Epoch query.
5. PSD and band power query.
6. Sample-rate drift and basic artifact detection.
7. BrainVision and BIDS adapters in `python_client`.
