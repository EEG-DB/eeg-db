# TLS 部署 / TLS deployment

## 默认启动 / Automatic TLS

省略证书配置即可启动。首次运行 `eegdb serve` 在 `<storage.data_dir>/tls/` 创建以下文件，重启时继续使用。离线命令不会生成证书。

With certificate settings omitted, the first `eegdb serve` creates these files in `<storage.data_dir>/tls/` and subsequent starts reuse them. Offline commands leave TLS files alone.

| 文件 / File | 用途 / Purpose |
| --- | --- |
| `ca.crt` | 可安全分发给客户端的公开 CA 证书 / Public CA certificate for clients |
| `server.crt` | HTTPS 和 TCP 共用的服务端证书 / Shared HTTPS and TCP certificate |
| `server.key` | 仅供服务端使用的私钥，请勿提交到 Git / Private server key. Keep out of version control. |

自动证书有效期为五年，包含 localhost、IPv4 和 IPv6 回环地址、生成时的主机名及本机单播 IP（不含链路本地地址）。CA 私钥只在生成时使用，不写入磁盘。文件不完整、损坏或过期时，服务端会停止启动。请从可信备份恢复整套文件，或停服后将原目录安全移走，再启动并向远程客户端分发新的 CA。公网域名或地址经常变动的部署建议使用自定义证书。

Automatic certificates last five years and cover localhost, both loopback addresses, the hostname and assigned global unicast addresses at issuance. The CA signing key stays in memory only during issuance. Missing, corrupt or expired identities block startup. Restore the set from a trusted backup or stop the server, securely move the old directory aside, start again and redistribute the new CA. Use a custom certificate for public DNS names or changing addresses.

本机同一系统用户通过 Python 客户端连接 `localhost`、`127.0.0.1` 或 `::1`，可自动读取 `~/.eegdb/tls/localhost-<端口>.crt`。这里只保存公开 CA，不修改系统信任库。跨用户或远程访问时，通过可信渠道复制 `ca.crt`。连接地址必须匹配证书，同时检查 `server.allowed_ips` 是否允许客户端连接。示例配置仅允许本机。

The Python client discovers a per-port public CA at `~/.eegdb/tls/localhost-<port>.crt` for loopback connections under the same OS account. System trust settings stay unchanged. For another account or host, obtain `ca.crt` through a trusted channel, use a name or IP covered by the certificate, and check `server.allowed_ips`. The example allows local clients only.

```bash
# Optional HTTPS only (server.http_enabled: true)
curl --cacert ./data/tls/ca.crt https://localhost:8080/health
eegdb-client --host db.example.org --http-url https://db.example.org:8080 \
  --ca-file /path/to/ca.crt --username admin --password "$EEGDB_PASSWORD" health
```

## 自定义证书 / Custom certificates

同时指定两个文件时，服务端直接使用该证书链及私钥。只提供一个文件或密钥不匹配时启动失败。客户端使用系统信任库或指定私有 CA。

Supply the certificate chain and matching key together. Missing or mismatched pairs block startup. Clients use system trust or an explicit private CA.

```yaml
server:
  tls_cert_file: /etc/eegdb/fullchain.pem
  tls_key_file: /etc/eegdb/privkey.pem
```

## Nginx 终止 TLS / TLS termination at Nginx

同机部署可把下面的设置合并到现有 `server` 段。此模式要求移除 EEGDB 证书路径。两个后端端口都使用明文，默认只绑定 `127.0.0.1`，只允许指定代理 IP。HTTP 必须由代理覆盖并发送唯一的 `X-Forwarded-Proto: https`。TCP 使用独立的 stream 代理。关闭不需要的协议。

For a same-host deployment, merge the following settings into `server` and omit certificate paths in EEGDB. Both backend ports use plaintext and default to a loopback bind. Only listed direct peers are accepted. HTTP requires the proxy to overwrite the forwarded scheme with a single HTTPS value. TCP requires a separate stream listener. Disable any unused protocol.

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

客户端使用 `--http-url https://db.example.org --host db.example.org --port 8443`。跨主机回源只能使用隔离且受信任的私网，绑定指定私网地址，并在两个列表中填写代理实际来源 IP。后端按直接连接的 IP 授信，无法区分同一地址上的不同进程。不要将回源端口暴露给不受信任的主机或本机用户。

Connect with `--http-url https://db.example.org --host db.example.org --port 8443`. For separate hosts, use an isolated trusted network, bind a specific private IP and list the proxy's actual source IP in both lists. Address checks cannot distinguish processes on the same host. Restrict backend access to trusted hosts and users.

[Nginx HTTP headers](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_set_header) · [Nginx stream TLS](https://nginx.org/en/docs/stream/ngx_stream_ssl_module.html)
