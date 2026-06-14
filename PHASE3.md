# Phase 3+ 工作展开

> Phase 2 已完成（见 `PHASE2.md`）。本文档将后续工作按优先级展开为可执行工作包。

---

## 当前基线（已完成）

| 阶段 | 范围 | 状态 |
|------|------|------|
| Phase 1 | SSTable、WAL、MemTable、EDF 导入、基础查询 | ✅ |
| Phase 2 | TCP/HTTP 流式写入、FLOAT32/EVENT、降采样、Compaction L0→L1、Arrow 导出、EDF 断点续传 | ✅ |

---

## Phase 3：AI 原生（「大模型就绪」）

### P3-1 存储深化

| 任务 | 说明 | 依赖 | 验收 |
|------|------|------|------|
| L1→L2 Compaction | 扩展 `pkg/engine/compaction/`，合并 L1 为更少大文件 | L0→L1 ✅ | ✅ |
| Bloom Filter | 写入 `FileFooter.BloomFilterOffset`；读路径跳过无关 Block | SSTable layout | ✅ |
| Retention Policy | 按 Study/时间自动过期 + GC | GC ✅ | ✅ 配置 `gc.retention_days` |
| Bundle 区间解码 (P1) | MCFB/FLAC 只解 `[start,end)` 样本 | MCFB P0 ✅ | ✅ 帧级跳过 + 测试 |
| WavPack 区间优化 | `0x13` 避免全段分配 | wavpacknative ✅ | ✅ 增量 unpack + 测试 |

### P3-2 查询与 API

| 任务 | 说明 | 依赖 | 验收 |
|------|------|------|------|
| 物理值转换 | 查询返回 μV（用 ChannelDef 的 physical min/max） | Channel Directory ✅ | ✅ HTTP `?physical=1` |
| 多通道并行查询 | 一次请求多 channel，服务端 goroutine 并行读 | 单通道查询 ✅ | ✅ `GET .../channels/data?ids=0,1,2` |
| Event 倒排索引 | 加速 `QueryEvents` 按类型/时间过滤 | Event Block ✅ | ✅ SQLite `study_events` 表 |
| 聚合查询 (PSD) | 频段能量、简单 PSD | 降采样 ✅ | `GET .../psd` 或 admin 工具 |

### P3-3 AI / 大数据接口

| 任务 | 说明 | 依赖 | 验收 |
|------|------|------|------|
| Chunk Iterator | 滑动窗口 `(study, ch, window_samples, stride)` | Arrow 导出 ✅ | ✅ `db.NewChunkIterator` + 测试 |
| NumPy 零拷贝 | Arrow → ndarray 无额外拷贝 | Arrow IPC ✅ | ✅ `query_channel_numpy` / `query_channels_numpy` |
| PyTorch DataLoader | 薄封装 Chunk Iterator | Chunk Iterator | ✅ `pytorch_chunk_dataset.py` 示例 |
| S3 冷分层 | L2+ 文件 offload 到对象存储；读时 pull | L1→L2 | ✅ `cold_storage` local/S3 + `RemoteKey` |

### P3-4 运维

| 任务 | 说明 | 验收 |
|------|------|------|
| 审计日志 | Study 创建/删除/导入/导出操作落盘 | ✅ JSONL `data/audit.log` |
| 后台 compaction 默认开启 | `compaction_interval` 生产推荐值写入 example | ✅ example 默认 `1h` |

**Phase 3 完成标准**：`go test ./... -short` 通过；Chunk Iterator + 物理值查询 + L1→L2 有集成测试。

---

## Phase 3 并行：实时上传增强（P1 遗留）

| 任务 | 说明 | 验收 |
|------|------|------|
| 环形缓冲区 | 多通道到达时间不一致时的对齐缓冲 | TCP 乱序到达仍正确 flush | ✅ `ring_buffer_window_ms` |
| 采样率自动检测 | 实际上传速率 vs 声明采样率偏差告警 | admin metrics / log warn |

---

## Phase 4：分布式 / 企业（远期）

| 工作包 | 内容 |
|--------|------|
| P4-1 元数据 | Raft 集群、Snowflake node 分配、多机 `snowflake_node_id` 协调 |
| P4-2 数据平面 | SSTable 跨节点复制、Study 级分片（单机多盘 → 多机） |
| P4-3 查询 | 分布式查询计划、跨 shard merge |
| P4-4 产品 | Web UI、多租户、FDA 合规审计链 |
| P4-5 性能 | GPU Direct Storage（可选） |

---

## 工程 / 开发者体验（跨阶段）

| 任务 | 状态 | 说明 |
|------|------|------|
| WavPack vendor 脚本 | ✅ | `scripts/setup-wavpack-vendor.sh`；`make vendor-wavpack` |
| macOS Bash 3.2 兼容 | ✅ | `scripts/eegdb.sh` 不用 `mapfile` |
| TCP 默认端口 8081 | ✅ | 避免 macOS ClashX 占用 9090 |
| `run server` HTTP+TCP | ✅ | `./scripts/eegdb.sh run server` |
| `eegdb.yaml` 不入库 | ✅ | `.gitignore` |
| CI 拉 vendor | ✅ | `.github/workflows/test.yml` 增加 vendor 步骤 |
| `run-server.sh` 打包脚本 | ✅ | dist 包内同时启动 HTTP+TCP |

---

## 建议实施顺序

```
P3-1 L1→L2 + Bloom
  ↓
P3-2 物理值 + 多通道查询
  ↓
P3-3 Chunk Iterator → NumPy → DataLoader
  ↓
P3-1 S3 冷分层 + P3-4 审计日志
  ↓
Phase 4（按产品需求选型）
```

---

## 参考

- 架构总览：`DESIGN.md` §13
- Phase 2 收口：`PHASE2.md`
- TCP 协议：`docs/TCP_UPLOAD.md`
