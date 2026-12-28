# 库、记录和身份

[文档目录](../../../README.md#文档目录) · [English](../../en/concepts/README.md)

以 sleep 和 eeg 两个项目为例。同一个用户可以在 sleep 写入，在 eeg 只有读取权限。这个用户的账户 ID 用于审计，与记录中的受试者编号无关。

- 数据库名称选择访问目标。重新创建同名库会得到新的持久化身份。
- 一条 Study 对应一次记录。保存创建响应的 ID，通道 ID 在该记录内寻址。
- 两晚记录分别建 Study，由管理员通过共享 Catalog 关联。普通账户只获得库内假名。

[信号坐标与时间](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/zh-CN/concepts/data-model.md) · [人员登记](../research/people.md)
