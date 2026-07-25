# Phase 3+ 剩余工作

> 事件、Trial、Epoch、ERP、PSD / 频段能量和质量分析已经完成。
> 本文档只保留尚未完成的后续工作。

---

## Phase 3：实时上传增强

| 任务 | 说明 | 验收 |
|------|------|------|
| 采样率漂移检测 | 实际上传速率与声明采样率偏差告警 | admin metrics、性能日志和可配置阈值 |

---

## TCP / Protobuf 协议迁移

当前协议兼容 fixture 和 CI 门禁已经建立，后续仍需：

1. 建立完整、版本化的 Protobuf schema。
2. 使用 Buf / protoc 确定性生成 Go 代码。
3. 通过双 codec 和 fuzz 测试证明新旧编码字节兼容。
4. 在兼容客户端发布后切换服务端并移除手写生成代码。

详细计划见 `docs/TCP_PROTOCOL_MIGRATION.md`。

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
Phase 3：采样率漂移检测
  ↓
TCP / Protobuf 正式生成代码迁移
  ↓
Phase 4（按产品需求选型）
```

---

## 参考

- 架构总览：`DESIGN.md` §13
- TCP 协议：`docs/TCP_UPLOAD.md`
- TCP / Protobuf 迁移：`docs/TCP_PROTOCOL_MIGRATION.md`
