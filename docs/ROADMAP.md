# EEGDB Roadmap

EEGDB currently provides the single-node storage path, HTTP and Protobuf v1 TCP
APIs, event/trial queries, epoch and ERP analysis, PSD and band power, quality
analysis, retention, backup, audit, and cold storage.

## Near term

- Detect declared-versus-observed sample-rate drift during realtime uploads and
  expose warnings through metrics and performance logs.
- Complete Python reader adapters for BrainVision, FIF/MNE, XDF/LSL, EEGLAB,
  and BIDS EEG.
- Add resumable BIDS dataset import and selected-study export in the Python
  client. Keep directory parsing outside the Go server.
- Extend artifact detection and quality summaries using the canonical event
  and quality models.

## Later

- Multi-node metadata coordination and node ID allocation.
- Study-level sharding, SSTable replication, and distributed query merging.
- Multi-tenant administration, compliance reporting, and an optional web UI.
- Evaluate GPU-assisted analysis only after measured workloads justify it.

Every completed feature must update or remove its roadmap entry in the same
commit.
