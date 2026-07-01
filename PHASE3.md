# Phase 3+ 工作展开

> Phase 2 已完成。本文档只保留尚未完成的后续工作。

---

## Phase 3：AI 原生（「大模型就绪」）

### P3-2 查询与 API

| 任务 | 说明 | 依赖 | 验收 |
|------|------|------|------|
| 聚合查询 (PSD) | 频段能量、简单 PSD | 降采样 ✅ | `GET .../psd` 或 admin 工具 |

---

## Phase 3 并行：实时上传增强（P1 遗留）

| 任务 | 说明 | 验收 |
|------|------|------|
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

## 建议实施顺序

```
P3-2 聚合查询 (PSD)
  ↓
Phase 3 并行：采样率自动检测
  ↓
Phase 4（按产品需求选型）
```

---

## 参考

- 架构总览：`DESIGN.md` §13
- TCP 协议：`docs/TCP_UPLOAD.md`
