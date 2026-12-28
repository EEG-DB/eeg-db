# 首次连接

[文档目录](../../../README.md#文档目录) · [首次启动](README.md) · [English](../../en/get-started/first-connection.md)

在同机 Studio 选择「连接服务器」，填写 `localhost`、`8081`、`default` 和登录凭证。首次打开空库时记录列表为空。远程连接需先按[部署指南](../deploy/README.md)设置允许地址与证书。

使用 [Go](../clients/go.md) 或 [Python](../clients/python.md) 写入测试记录。成功后按返回的 Study ID 查找 `tcp-demo`。重复执行会新增记录。连接失败先查[TCP 错误](../tcp-protocol/errors.md)。
