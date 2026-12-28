# Read one channel

[Documentation](../../../README.en.md#documentation) · [Query signal windows](README.md) · [简体中文](../../zh-CN/query-data/channel-query.md)

Supply `study_id` and `channel_id` in `QueryChannelRequest`. At 256 Hz these two ranges are equivalent. Both exclude the upper bound.

- `start_index=256`, `end_index=512`
- `start_time_us=1000000`, `end_time_us=2000000`

Send one pair only. Explicitly set the start even when zero. For calibrated values request `physical=true` and inspect the returned type and unit.

For spans `(256,100)` and `(400,112)` there are 212 values. Place the first 100 at 256–355 and resume at 400, preserving the gap.
