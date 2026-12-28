# 在中断后继续上传

[文档目录](../../../README.md#文档目录) · [写入信号和事件](README.md) · [English](../../en/write-data/resumable-upload.md)

在 256 Hz 通道上已发送两批各 256 点，第二批确认丢失。先重连原库，再决定重发位置。

1. 用原 Study ID 调用 `GetStudyRequest`，设置 `include_coverage=true`。核对源文件和通道定义。
2. 若覆盖为 `[0,512)`，先核实内容，避免重复覆盖。若仅有 `[0,256)`，恢复 `importing` 后从 256 继续。
3. 单独读取已提交的事件，避免重复追加。失败时可用 `failed` 和 `ingest_error` 保存原因。
4. 刷盘后逐通道检查预期区间，保留源数据自身的缺口。信号变更后重新核对标注修订。
