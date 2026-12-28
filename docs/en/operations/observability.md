# Logs and diagnostics

[Documentation](../../../README.en.md#documentation) · [Operations](README.md) · [简体中文](../../zh-CN/operations/observability.md)

```yaml
logging:
  level: info
  format: auto
  perf_enabled: true
  perf_verbose: false
  slow_threshold_ms: 100
  access_log:
    enabled: true
    path: ./data/logs/access.log
    include_query: false

diagnostics:
  metrics_enabled: true
  pprof_enabled: false

audit:
  enabled: true
  max_size_mb: 100
  max_backups: 10
```

Runtime logs go to stderr by default. HTTP and TCP share access settings and use the main stream when the path is empty. Keep query logging disabled for sensitive parameters. Manage runtime and access retention in the hosting environment. The rotating JSONL audit log resides at `<storage.data_dir>/audit.log`.

Correlate by process `log_id`, HTTP `X-Request-ID` or TCP connection and request IDs. Internal traces use `trace_id`. Filter slow operations by `category=perf` and `duration_ms`. With HTTP enabled, use an administrator token for Prometheus metrics and runtime logging controls. GET reads the process settings. PUT and PATCH adjust level, performance logging and thresholds. Enable pprof only for restricted diagnostic access.

[Troubleshooting](troubleshooting.md)
