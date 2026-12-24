# EEGDB Server

在一台机器上运行 `eeg-db`，让不同成员用自己的账户访问同一批 EEG/MEG 记录。管理员可以把写入权限授给标注人，把读取权限授给分析人员。客户端通过 TLS TCP 或 HTTPS 查询真实覆盖区间、保存标注并读取冻结版本。

EEGDB Server shares recordings across a team. It authenticates users, grants access per database, limits queries and audits operations. [EEGDB Storage](https://github.com/EEG-DB/eegdb-storage) manages the underlying data and can also run inside a local application.

[部署与配置 / Deploy](docs/operations/deploy.md) · [TCP](docs/TCP_PROTOBUF_V1.md) · [HTTP](docs/API.md) · [运维与开发 / Guides](docs/README.md)

<a id="快速开始"></a>

## 在本机启动 / Run locally

需要 Go 1.25、支持 CGO 的 C 编译器、Make 和 Git。首次从空目录取源码。已经有三个同级仓库时从第二段开始。示例使用本机回环地址，保留已有配置。

Start in an empty directory or skip the clone commands if the three source checkouts already share a parent. Use Go 1.25, a C compiler and Make.

```bash
git clone https://github.com/EEG-DB/eeg-db.git
git clone https://github.com/EEG-DB/eegdb-storage.git
git clone https://github.com/EEG-DB/eegdb-codec.git
```

```bash
if [ -f go.work ]; then
    go work use ./eeg-db ./eegdb-storage ./eegdb-codec
else
    go work init ./eeg-db ./eegdb-storage ./eegdb-codec
fi
cd eeg-db
make build
test -e eegdb.yaml || cp config.example.yaml eegdb.yaml
./bin/eegdb --config eegdb.yaml serve
```

1. 首次交互启动按提示创建全局管理员。保持进程运行。
2. 在同一系统用户的 [Studio](https://github.com/EEG-DB/eegdb-studio) 连接 `localhost:8081`，选择 `default`，登录后导入一条测试记录。
3. 如需 HTTP，将 `eegdb.yaml` 的 `server.http_enabled` 改为 `true` 并重启。在 `eeg-db` 目录的另一终端执行下方命令，预期得到 `{"status":"ok"}`。

```bash
curl --cacert ./data/tls/ca.crt https://localhost:8080/health
```

On first launch, create the global administrator. Connect Studio to `default` over TLS TCP on localhost port 8081. For the health check above, enable HTTPS and restart. For later starts, run the final serve command from the same directory.

## 让团队加入 / Invite a team

先检查[证书与客户端地址](docs/TLS.md)，再[创建独立账户并按库授权](docs/operations/access.md)。用普通账户完成[第一轮写入和查询](docs/API.md)，最后演练[备份与恢复](docs/operations/backup.md)。服务运行时由它独占库目录，客户端通过协议访问。

[示例配置 / Configuration](config.example.yaml) · [许可 / License](LICENSE) · [商业授权 / Commercial license](COMMERCIAL_LICENSE.md)
