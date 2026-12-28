# 完成一次团队复核

[文档目录](../../../README.md#文档目录) · [English](../../en/tutorials/README.md)

准备一个测试库、一名复核人和两名标注人。三人各自登录并具有该库写权限。使用合成记录。

1. [导入记录](../write-data/README.md)，确认状态为 `ready`，保存 Study ID。
2. 管理员[登记人员](../research/people.md)，复核人[创建盲标任务](../research/annotations.md)。
3. 每人独立提交一次。收齐后复核人保存理由和标签，发布共识并记录结果集 ID 与修订。
4. [冻结版本](../research/datasets.md)后按[窗口](../query-data/README.md)读取。核对覆盖与发布标签。信号变更时先复核标注。
