# 写入信号和事件

[文档目录](../../../README.md#文档目录) · [English](../../en/write-data/README.md)

使用具有写权限的 [TCP 会话](../tcp-protocol/handshake.md)。首次尝试可直接运行[读写示例](../clients/README.md)。

| 消息 | 如何验证 |
| --- | --- |
| `CreateStudyRequest` | 核对通道、采样率和标定，保存 `study.study_id` |
| `UpdateStudyRequest` | 分批导入开始前将 `ingest_state` 设为 `importing` |
| `WriteBatchRequest` | 按通道指定起点、类型、点数和 `samples_le`，核对 `written` |
| `WriteEventsRequest` | 事件单独提交，核对事件数量 |
| `FlushStudyRequest` | 刷盘并核对各通道覆盖范围，确认完整后更新到 `ready` |

## 批次与事件

一条 `WriteBatchRequest` 表示单通道连续采样。若通道从索引 0 写入 256 点，随后漏采 20 点，下一批应从 276 开始。`sample_count` 填实际点数，INT24 每点用 4 个字节承载。

采集事件通过 `WriteEventsRequest.events` 单独追加，`onset_us` 使用采集时钟。与相对时间窗口比较前先减去记录原点。重连时用 `ReadEventsRequest` 核对已保存事件，避免重复。

## 上传前

固定通道编号、类型、采样率与标定范围。索引从 0 开始，每条通道独立寻址。HTTP JSON 单点和批次使用 INT16，其他样本类型可用 Protobuf。[TCP 类型表](../reference/tcp-protobuf.md)列出每点的字节数。HTTP 请求体限制见 [API](../reference/http-api.md)。

TCP 分批导入在写入前发送 `UpdateStudyRequest` 将状态设为 `importing`，核对全部通道、事件与刷盘结果后设为 `ready`。失败时可标记 `failed`。HTTP Study 更新当前不接收该字段。需要显式管理状态的客户端使用 TCP。

## 连接中断

- 保存 Study ID、通道和最后确认的索引范围。重新连接原库，通过 `GetStudyRequest.include_coverage=true` 核对真实覆盖和传输令牌，续传前重新进入 `importing`。
- `written` 表示本批接收数量。超时后先确认哪些位置已存在，再补写缺失范围。覆盖同一位置可能影响已保存标签的适用性。事件追加另行核对，避免重复。
- 读取时按 `spans` 放回原位置，核对采样率、点数和标定单位。大规模下载按 `next_index` 前进，完成后复核令牌。需要跨记录可复现读取时使用[快照窗口](../query-data/README.md)。

[数据与时间](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/zh-CN/concepts/data-model.md)
- [在中断后继续上传](resumable-upload.md)
