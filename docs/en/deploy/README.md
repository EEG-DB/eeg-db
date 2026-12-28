# Deploy a shared server

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/deploy/README.md)

Resolve configuration in order from `--config`, `EEGDB_CONFIG` and `./eegdb.yaml`. Pin the working directory and account. Start with a fresh schema 8 directory. On Linux and macOS restrict the database directory and its meta, wal and sstables subdirectories to the owner (0700). Keep authentication enabled. Add only required addresses to `server.allowed_ips` (empty allows all). Verify TLS names on port 8081 or enable HTTPS on 8080 and restart.

## Paths

| Path below `storage.data_dir` | Purpose |
| --- | --- |
| `databases/<name>/` | One Storage directory per database |
| `catalog/catalog.db` | Shared person registry |
| `accounts/` | Accounts and credentials |
| `tls/` | Certificates and private keys |
| `audit.log` | Audit events when enabled |

## Resource controls

| Group | Example settings |
| --- | --- |
| `query` | 1,000,000 samples, unlimited separate read cap, 16 concurrent requests and a 30 s HTTP timeout |
| `storage` | Two generations per Study, 64 MiB threshold per table, flush every five minutes |
| Storage codecs | 60 s block cap, 1 s coding segments, lz4 / zstd / smallest for flush / L1 / L2, 256 MiB target and hourly compaction |
| `gc` | Hourly checks and 24 h grace. Zero retention days disables age-based deletion. |
| `cold_storage` | Disabled. Protect the separate directory when offloading level 2. |
| `cluster.snowflake_node_id` | Assign distinct IDs from 0 to 1023. Example uses 1. |
| `logging`, `diagnostics`, `audit` | 100 ms slow threshold, metrics on, pprof off, ten 100 MB audit files |

Pin the working directory, protect the data root and allow only the required clients. Distribute the public CA, verify hostnames and test with a scoped user. Review query budgets, retention and cold data before ingesting a production cohort.

[CLI](../manage/README.md) · [Recovery](../operations/backup.md)
