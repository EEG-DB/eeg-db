# 写入一条记录，读回一个窗口 / Upload and read back

准备有写权限的测试账户。HTTP 以下路径都以 `/api/v1/databases/{databaseID}/studies` 开头。TCP 使用同一个已授权数据库会话。完整的[HTTP 示例](../API.md)写入四个 INT16 样本。

| 步骤 | HTTP | TCP Protobuf |
| --- | --- | --- |
| 创建记录 | `POST` 到集合路径，保存响应的 `study_id` | `CreateStudyRequest`，保存 `study.study_id` |
| 连续写入 | `POST /{studyID}/batch?channel=0` | `WriteBatchRequest` 提供通道、类型、起点、点数与小端字节 |
| 单独写事件 | `POST /{studyID}/events` 追加，`PUT` 替换 | `WriteEvents`，核对确认数量 |
| 请求刷盘 | `POST /{studyID}/flush` | `FlushStudy` |
| 读单通道 | `GET /{studyID}/channels/0/data?idx_start=0&idx_end=4` | `QueryChannelRequest` 或分页 `ReadBatch` |

## 上传前 / Before sending

固定通道编号、类型、采样率与标定范围。索引从 0 开始，每条通道独立寻址。HTTP JSON 单点和批次使用 INT16，其他样本类型可用 Protobuf。[TCP 类型表](../TCP_PROTOBUF_V1.md)列出每点的字节数。HTTP 请求体限制见 [API](../API.md)。

TCP 分批导入在写入前发送 `UpdateStudyRequest` 将状态设为 `importing`，核对全部通道、事件与刷盘结果后设为 `ready`。失败时可标记 `failed`。HTTP Study 更新当前不接收该字段。需要显式管理状态的客户端使用 TCP。

## 连接中断 / Interrupted upload

- 保存 Study ID、通道和最后确认的索引范围。重新连接原库，通过 `GetStudyRequest.include_coverage=true` 核对真实覆盖和传输令牌，续传前重新进入 `importing`。
- `written` 表示本批接收数量。超时后先确认哪些位置已存在，再补写缺失范围。覆盖同一位置可能影响已保存标签的适用性。事件追加另行核对，避免重复。
- 读取时按 `spans` 放回原位置，核对采样率、点数和标定单位。大规模下载按 `next_index` 前进，完成后复核令牌。需要跨记录可复现读取时使用[快照窗口](windows.md)。

Keep the server-issued study ID and per-channel progress. On reconnect inspect coverage before retrying and check appended events separately. Use TCP for explicit ingest-state transitions. Verify both the visible samples and their positions.

[数据与时间 / Model](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/zh-CN/concepts/data-model.md) · [文档目录 / Guides](../README.md)
