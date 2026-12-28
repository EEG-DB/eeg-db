# TLS 部署

[文档目录](../../../README.md#文档目录) · [认证与授权](README.md) · [English](../../en/security/tls.md)

同一台机器上的首次连接可直接使用自动 TLS。已有证书时配置证书链和私钥。由反向代理负责 TLS 时，先限制代理到后端的访问范围。

## 默认启动

省略证书配置即可启动。首次运行 `eegdb serve` 在 `<storage.data_dir>/tls/` 创建以下文件，重启时继续使用。离线命令不会生成证书。

| 文件 | 用途 |
| --- | --- |
| `ca.crt` | 可安全分发给客户端的公开 CA 证书 |
| `server.crt` | HTTPS 和 TCP 共用的服务端证书 |
| `server.key` | 仅供服务端使用的私钥，请勿提交到 Git |

自动证书有效期为五年，包含 localhost、IPv4 和 IPv6 回环地址、生成时的主机名及本机单播 IP（不含链路本地地址）。CA 私钥只在生成时使用，不写入磁盘。文件不完整、损坏或过期时，服务端会停止启动。请从可信备份恢复整套文件，或停服后将原目录安全移走，再启动并向远程客户端分发新的 CA。公网域名或地址经常变动的部署建议使用自定义证书。

本机同一系统用户通过 Studio 连接 `localhost`、`127.0.0.1` 或 `::1`，可自动读取 `~/.eegdb/tls/localhost-<端口>.crt`。这里只保存公开 CA，不修改系统信任库。跨用户或远程访问时，通过可信渠道复制 `ca.crt`。连接地址必须匹配证书，同时检查 `server.allowed_ips` 是否允许客户端连接。示例配置仅允许本机。

```bash
# Optional HTTPS only (server.http_enabled: true)
curl --cacert ./data/tls/ca.crt https://localhost:8080/health
```

## 自定义证书

同时指定两个文件时，服务端直接使用该证书链及私钥。只提供一个文件或密钥不匹配时启动失败。客户端使用系统信任库或指定私有 CA。

```yaml
server:
  tls_cert_file: /etc/eegdb/fullchain.pem
  tls_key_file: /etc/eegdb/privkey.pem
```

## Nginx 终止 TLS

同机部署可把下面的设置合并到现有 `server` 段。此模式要求留空 EEGDB 证书路径。两个后端端口都使用明文，默认只绑定 `127.0.0.1`，只允许指定代理 IP。HTTP 必须由代理覆盖并发送唯一的 `X-Forwarded-Proto: https`。TCP 使用独立的 stream 代理。关闭不需要的协议。

```yaml
server:
  tls_mode: proxy
  bind_address: 127.0.0.1
  trusted_proxies: [127.0.0.1]
  allowed_ips: [127.0.0.1]
  http_enabled: true
  http_port: 8080
  tcp_enabled: true
  tcp_port: 8081
```

```nginx
http {
    server {
        listen 443 ssl;
        ssl_certificate /etc/nginx/fullchain.pem;
        ssl_certificate_key /etc/nginx/privkey.pem;
        location / {
            proxy_set_header X-Forwarded-Proto $scheme;
            proxy_pass http://127.0.0.1:8080;
        }
    }
}
stream {
    server {
        listen 8443 ssl;
        ssl_certificate /etc/nginx/fullchain.pem;
        ssl_certificate_key /etc/nginx/privkey.pem;
        proxy_pass 127.0.0.1:8081;
    }
}
```

Studio 连接 `db.example.org` 的 TCP 8443 端口，HTTP 调用方访问 `https://db.example.org`。跨主机回源只能使用隔离且受信任的私网，绑定指定私网地址，并在两个列表中填写代理实际来源 IP。后端按直接连接的 IP 授信，无法区分同一地址上的不同进程。不要将回源端口暴露给不受信任的主机或本机用户。

[部署](../deploy/README.md)
