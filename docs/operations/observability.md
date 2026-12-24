# 日志与诊断 / Logs and diagnostics

排查一次慢查询时，先从响应取得请求 ID，随后依次核对访问日志、执行耗时和审计操作。运行日志默认写入标准错误。`logging.access_log` 同时控制 HTTP 和 TCP，留空 `path` 时共用主日志流。查询参数可能含敏感信息，示例关闭记录。主日志和访问日志可交给部署环境归档。

按 `log_id` 区分服务进程，按 `request_id` 关联访问、性能和审计记录。HTTP 会回传 `X-Request-ID`。TCP 另有 `connection_id`。内部操作可按 `trace_id` 追踪。查看 `category=perf`、操作名与 `duration_ms` 定位慢调用。审计事件以 JSONL 写入 `<storage.data_dir>/audit.log`，按配置大小轮转并保留备份。

启用 HTTP 后使用管理员凭证读取 `/metrics` 的 Prometheus 指标。`GET /api/v1/process/admin/logging` 查看日志设置，PUT 或 PATCH 调整进程日志等级、性能日志与慢操作阈值。`/api/v1/process/admin/debug/pprof/` 仅在开启 pprof 时注册，建议只在受限网络排查期间开放。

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

## English

Runtime logs go to stderr by default. HTTP and TCP share access settings and use the main stream when the path is empty. Keep query logging disabled for sensitive parameters. Manage runtime and access retention in the hosting environment. The rotating JSONL audit log resides at `<storage.data_dir>/audit.log`.

Correlate by process `log_id`, HTTP `X-Request-ID` or TCP connection and request IDs. Internal traces use `trace_id`. Filter slow operations by `category=perf` and `duration_ms`. With HTTP enabled, use an administrator token for Prometheus metrics and runtime logging controls. GET reads the process settings. PUT and PATCH adjust level, performance logging and thresholds. Enable pprof only for restricted diagnostic access.

[故障排查 / Troubleshooting](troubleshooting.md) · [文档目录 / Guides](../README.md)
