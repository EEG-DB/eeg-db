# 读取单个通道

[文档目录](../../../README.md#文档目录) · [查询信号窗口](README.md) · [English](../../en/query-data/channel-query.md)

`QueryChannelRequest` 必须携带 `study_id` 和 `channel_id`。以下两个范围在 256 Hz 下等价，均包含起点并排除终点。

- `start_index=256`, `end_index=512`
- `start_time_us=1000000`, `end_time_us=2000000`

每次只传一对边界。起点为零时也显式赋值。请求标定值时设置 `physical=true`，按返回类型和单位解释数据。

若 `spans` 为 `(256,100)` 和 `(400,112)`，则有 212 点。前 100 个值对应索引 256–355，其后从 400 恢复，缺口保留。
