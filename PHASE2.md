# Phase 2 实施计划

> 目标：生产可用 — 「科研友好」  
> 外部格式：**FIF / CDT 等由 Python 客户端经 TCP 上传**，服务端不实现 FIF/CDT 解析器。

## 已完成

| 项 | 说明 |
|----|------|
| LZ4 二次压缩 | `pkg/compress/composite.go`，SSTable algo `0x10`，32ch 规模 raw_ratio ≈ 0.43 |
| P2-1 | Gorilla FLOAT32、typed memtable、TCP 多类型写入、`docs/TCP_UPLOAD.md` |
| P2-2 | `pkg/query/downsample.go`、`QueryChannelDownsample`、HTTP `?downsample=N` |
| P2-3 | `QueryEvents`、`GET .../events` |
| P2-4 | `pkg/engine/compaction/` L0→L1、`POST /api/v1/admin/compact` |
| P2-5 | Arrow IPC 导出、`ImportEDFPartial`/`ImportEDFResume` 断点续传 |

### Phase 2 收口（2026-06-02 补充）

| 项 | 说明 |
|---|---|
| 后台 compaction | `CompactionInterval` + `RunCompactionAll()` |
| float32 时间查询 | `QueryChannelFloat32Range` + HTTP `start/end` |
| EDF+ 事件 API 测试 | `TestAPIImportEDFPlusEventsQuery` |
| 导入失败自动 job | `ImportIncompleteError` + HTTP 202 + `resume_job_id` |
| 续传 header | `X-Resume-Job` 与 `resume_job_id` 表单均支持 |

---

## 工作包顺序（依赖关系）

```
P2-1 多类型存储 + Gorilla + TCP 写入完善 ✅
  ↓
P2-2 降采样查询 ✅
P2-3 事件查询 ✅
  ↓
P2-4 Compaction（L0→L1） ✅
  ↓
P2-5 Arrow 导出 + EDF 导入断点续传 ✅
```

---

## P2-1：FLOAT32 / EVENT + Gorilla + TCP 多类型写入 ✅

- [x] Typed memtable + Flush FLOAT32/EVENT
- [x] `pkg/compress/gorilla.go`
- [x] `WriteContinuousBatch` / `QueryChannelFloat32ByIndex`
- [x] `AppendEvents`
- [x] TCP `0x12`/`0x13`/`0x14`
- [x] `docs/TCP_UPLOAD.md`

---

## P2-2：降采样查询 ✅

- [x] `DownsampleInt16` (mean/max/min)
- [x] `GET .../data?downsample=N&method=mean`
- [x] HTTP tests

---

## P2-3：事件查询 ✅

- [x] `QueryEvents` + filter
- [x] `GET /api/v1/studies/{id}/events`

---

## P2-4：Compaction ✅

- [x] `SSTableRef.Level` / `Tombstone`
- [x] `CompactStudyL0` → L1
- [x] `POST /api/v1/admin/compact?study_id=`

---

## P2-5：Arrow + EDF 续传 ✅

- [x] Apache Arrow IPC (`GET .../channels/{ch}/arrow`)
- [x] `{dataDir}/import_jobs/{job_id}.json`
- [x] `ImportEDFPartial` / `ImportEDFResume` / `resume_job_id`

---

## 执行记录

| 日期 | 包 | 状态 |
|------|-----|------|
| 2026-06-02 | LZ4 | ✅ |
| 2026-06-02 | P2-1 | ✅ |
| 2026-06-02 | P2-2 | ✅ |
| 2026-06-02 | P2-3 | ✅ |
| 2026-06-02 | P2-4 | ✅ |
| 2026-06-02 | P2-5 | ✅ |

**Phase 2 完成标准**：`go test ./... -short` 通过 ✅
