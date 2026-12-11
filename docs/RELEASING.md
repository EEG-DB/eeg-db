# 发布 EEGDB

| 组件 | 仓库 | 对外标识 |
| --- | --- | --- |
| 压缩库 | [eegdb-codec](https://github.com/eegdb/eegdb-codec) | Go 模块 `github.com/eegdb/eegdb-codec`，C 解码库 |
| 嵌入式存储 | [eegdb-storage](https://github.com/eegdb/eegdb-storage) | Go 模块 `github.com/eegdb/eegdb-storage`，Python 包 `eegdb-storage` |
| 服务端 | [eegdb](https://github.com/eegdb/eegdb) | Go 模块 `github.com/eegdb/eegdb`，命令 `eegdb` |
| Python 客户端 | [eegdb_client_py](https://github.com/eegdb/eegdb_client_py) | Python 包及 CLI `eegdb-client`，导入名 `eegdb_client` |

## 依赖和发布顺序

1. 先确定各仓库的发布提交。审查将公开的分支、tag 和历史，核对脑电样本的来源与再分发授权，检查论文草稿、附件和凭据。公开的测试流程使用合成 EDF/BDF/FIF。
2. 发布 codec，确认外部用户可以下载该版本。若新算法会写入归档文件，验证旧数据能用新版本读回，并记录降级时可读的算法范围。
3. 在 storage 中更新 codec 依赖并提交 `go.mod`、`go.sum`，通过 Go 和绑定测试后再发布 storage。Python wheel 和 C SDK 从发布提交构建，附带项目及原生依赖的许可文本。
4. 在服务端中更新 storage 和 codec 依赖。用对外的 Go 模块版本构建服务端，并对照已选定的 Python 客户端版本运行协议同步检查和上传测试。
5. 发布客户端源码包。给客户端文档写明经过联调的服务端版本和 storage wheel 获取方式。分发桌面二进制之前核对实际打包的 PyQt6、PyQt6-Fluent-Widgets 等依赖的许可及源码提供方式。GitHub Actions 的构建产物需显式上传到 Release 或发布到包索引，才是文档中可用的安装入口。

## 发布前验证

从无私有凭据且没有本地 Go workspace 的环境检出发布提交，在三个 Go 模块分别运行：

```bash
GOWORK=off go mod download
GOWORK=off CGO_ENABLED=1 go test -short ./...
```

在服务端跑通 [快速开始](../README.md#快速开始) 的启动、登录、合成 EDF 上传和查询。在 storage 跑通 Go 示例的关闭、重开和读回，在目标平台安装构建后的 Python wheel，检查其许可文本和原生库。客户端在一个全新的环境安装基础包验证 CLI，再用 GUI extra 验证桌面启动。版本说明记录通过验证的平台，并区分已发布功能和实验选项。
