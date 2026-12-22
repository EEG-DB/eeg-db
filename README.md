# EEGDB 服务端 / EEGDB Server

EEGDB 管理多数据库、账户、信号、采集事件和科研数据。Studio 通过 TLS TCP 连接，也可以为其他应用启用 HTTPS。服务端提供原始或标定样本、真实覆盖区间、事件和标注。文件转换、滤波、重参考、频谱、ERP、质检和按人分组由 [Studio](https://github.com/EEG-DB/eegdb-studio) 执行。

<a id="快速开始"></a>

## 快速开始 / Quick start

将三个 Go 仓库置于同一父目录，使用 Go 1.25、C 编译器和 Make。在父目录初始化工作区。已有 `go.work` 时将第一行换成 `go work use ./eeg-db ./eegdb-storage ./eegdb-codec`。配置文件已存在时直接使用。

Place the three Go checkouts under one parent and install Go 1.25, a C compiler and Make. Start in that parent. With an existing workspace replace the first command with `go work use ./eeg-db ./eegdb-storage ./eegdb-codec`. Skip the copy if you already have a configuration.

```bash
go work init ./eeg-db ./eegdb-storage ./eegdb-codec
cd eeg-db
make build
cp config.example.yaml eegdb.yaml
./bin/eegdb --config eegdb.yaml serve
```

首次交互启动按提示创建全局管理员。选择 `default` 库，使用本机 TCP 8081 连接。示例配置只允许回环地址。需要 HTTPS 时设置 `server.http_enabled: true` 并重启，默认端口 8080。配置路径按 `--config`、`EEGDB_CONFIG`、`./eegdb.yaml` 的顺序选择。

## 使用路径

1. 通过 Studio 导入记录或使用 [TCP](docs/TCP_PROTOBUF_V1.md) 写入通道和事件。使用 [HTTP](docs/API.md) 管理账户、授权和运维。
2. [登记受试者](docs/PEOPLE.md)，[核对重复信号](docs/DUPLICATES.md)，[提交和发布标注](docs/ANNOTATIONS.md)。
3. 提交含明确分组的[数据集版本](docs/DATASETS.md)。指定快照 ID [批量读窗](docs/windows.md)，在客户端执行分析。

## English

EEGDB serves multiple databases with account and permission management, raw or calibrated samples, sparse coverage, acquisition events and research records. Studio handles file conversion, filtering, referencing, spectrum and ERP calculations, quality detection and subject assignment.

Follow the quick start above. The first interactive launch prompts for a global administrator. Connect to `default` on TLS TCP port 8081. The example allows loopback only. Enable `server.http_enabled` and restart for HTTPS on port 8080. Configuration precedence is `--config`, `EEGDB_CONFIG`, then `./eegdb.yaml`.

Import in Studio or write channels and events over TCP. Use HTTP for account administration. Register verified people, check duplicates and publish reviewed labels. Submit explicit splits to freeze a dataset. Read its windows by snapshot ID for reproducible analysis.

[文档 / Documentation](docs/README.md) · [配置 / Configuration](config.example.yaml) · [TLS](docs/TLS.md) · [PolyForm Noncommercial 1.0.0](LICENSE) · [商业授权 / Commercial license](COMMERCIAL_LICENSE.md)
