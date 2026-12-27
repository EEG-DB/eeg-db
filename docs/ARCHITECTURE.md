# 从客户端到数据库 / Request lifecycle

例如分析程序需要读取 `default` 库中 C3 通道的第 2 秒。客户端选择记录、通道和范围，服务端确定谁在读、可访问哪个库以及本次能读多少。Storage 从该库读取样本和有效区间，服务端将它们编码回传。

```mermaid
flowchart LR
  H[HTTPS request] --> A[Account and database grant]
  T[TLS TCP session] --> A
  A --> L[Database lease]
  L --> S[Application services]
  S --> D[Storage]
  D --> R[Samples and spans]
  R --> E[Response encoding]
```

## 实例和租约 / Instances and leases

[命令行](../cmd/eegdb/cli.go)选择配置与运行方式，[bootstrap](../internal/bootstrap)组装协议服务，[运行时](../pkg/server)管理数据库。租约让请求在使用某个实例期间持有对它的引用。不同入口的释放时机有所不同。

| 入口 | 取得和释放 | 定位代码 |
| --- | --- | --- |
| HTTPS | 每个数据库请求解析目标库和权限，`AcquireHTTP` 提供服务和任务控制器，处理结束即释放。进程级账户和日志接口独立于库选择 | [路由](../internal/transport/httpapi/routes.go) |
| TLS TCP | 握手授权后持有库租约，后续请求重复相同的 `database_id`，连接关闭时释放。仅获取库列表的 `catalog_only` 连接不持有库租约 | [会话与分派](../internal/transport/tcpapi) |
| 离线命令 | 在当前进程打开数据库，任务结束后释放。运行前先停掉占用相同目录的服务 | [命令入口](../cmd/eegdb/command_database.go) |

## 追踪一次操作 / Trace an operation

1. **读取信号**。在[应用层](../internal/application)核对通道、请求边界、并发与样本预算。`QuerySignal` 接收索引或相对时间，返回原始或标定样本和有效区间。混合采样率的窗口按频率分开请求。
2. **写入信号**。[HTTP](../internal/transport/httpapi/handlers_channel_write.go) 和 [TCP](../internal/transport/tcpapi/protobuf_handlers.go) 解析类型、起点和点数。客户端按[写入确认](api/signals.md)保存进度。数据在库内的生命周期见 [Storage 写入路径](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/zh-CN/internals/write-path.md)。
3. **提交标注**。[科研服务](../internal/application/services_study.go)通过 `ReviewScope` 把已认证的操作人与 Study 绑定。Storage 执行归属、发布和任务规则。用户从 HTTP 与 TCP 进入同一套科研操作。
4. **查询人员**。多个数据库使用共享 Catalog，记录关联按持久化实例限定。同名重建的数据库具有独立身份。服务端根据[账户权限](operations/access.md)过滤响应。

排查时先按 `request_id` 找到对应日志，再检查库名、Study、通道、范围和预算。HTTP 与 TCP 使用各自的协议错误表示。

HTTP leases last one request. A TCP lease lasts one authorized session. Both use shared application services and pass trusted actors to Storage. Refer to the [engine architecture](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/en/internals/architecture.md) for directory layout and persistence.

[开发验证 / Testing](TESTING.md) · [文档目录 / Guides](README.md)
