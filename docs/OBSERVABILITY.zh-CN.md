# EEGDB 日志与可观测性

EEGDB 的日志设计采用与 InfluxDB 类似的思路：应用输出结构化运行日志，并将访问日志、性能日志、审计日志、Prometheus 指标和 Go 运行时诊断分开处理。

所有日志文件都由 `pkg/logging` 统一创建、轮转和关闭。HTTP、TCP、数据库及审计编码器只接收注入的 Logger 或 Writer，不负责解析日志路径，也不直接打开日志文件。

## 日志种类

- 运行日志：默认写入标准错误流，由 Docker、systemd 或日志采集器负责保存、按 `level` 过滤和轮转。文本格式为 `时间 等级 字段...`，时间精确到毫秒，不包含 `time=` 和 `level=` 前缀。
- 访问日志：`logging.access_log.enabled` 同时控制 HTTP 请求和 TCP 消息日志。`path` 为空时写入主日志流；设置路径后，两种协议都写入同一个独立 access 文件。
- 性能日志：记录 HTTP、TCP 及内部操作的慢调用，带有 `category=perf`、关联 ID、操作名称和 `duration_ms` 等字段。默认只突出慢操作。
- 审计日志：写入 `<storage.data_dir>/audit.log`，是 JSONL 格式，记录数据变更、调用方信息、`request_id` 和进程级 `log_id`。

每次进程启动都会生成一个 `log_id`，用于关联同一次运行中的记录。每个 HTTP 请求都有 `X-Request-ID`；客户端传入合法值时沿用，否则由服务端生成并写回响应头。每个 TCP 连接具有 `connection_id`，每条 TCP 消息具有 `request_id`。内部性能操作使用独立的 `trace_id`。

## 配置示例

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

审计日志达到 `max_size_mb` 后会生成 `audit.log.1`、`audit.log.2` 等备份。主日志和可选的 access 文件遵循 InfluxDB 常用部署方式，建议交给 journald、Docker 日志驱动、logrotate 或采集系统管理轮转；不要按 INFO、DEBUG、ERROR 分别打开三个应用文件，因为一次请求的上下文会被拆散。采集端可以按结构化 `level` 字段分别索引或路由。

## 指标和诊断

- `GET /metrics`：Prometheus 文本格式，包含 HTTP 请求数、状态码、耗时总量、响应字节数、并发请求、TCP/内部操作耗时、存储指标及 Go runtime 指标；启用鉴权时要求进程管理员 token。
- `GET /api/v1/process/admin/debug/pprof/`：Go pprof 入口，仅在 `diagnostics.pprof_enabled: true` 时注册。启用鉴权后，该路径要求进程管理员权限。
- `GET /api/v1/process/admin/logging`：查看进程级运行时日志设置。
- `PUT` 或 `PATCH /api/v1/process/admin/logging`：动态调整整个进程的日志等级、性能日志和慢操作阈值。

进程账户独立存放在 `<storage.data_dir>/process`，通过
`POST /api/v1/process/auth/login` 获取短期 Bearer token。任意作用域的 `admin` token
均可访问这些端点；数据库 `read`、`write` token 会被拒绝。

生产环境建议保持 pprof 关闭，只在受限网络中临时启用。抓取 `/metrics` 时应使用管理员 Bearer token，并继续通过网络策略限制来源。
