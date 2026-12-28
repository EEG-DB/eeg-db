# TLS deployment

[Documentation](../../../README.en.md#documentation) · [Security](README.md) · [简体中文](../../zh-CN/security/tls.md)

## Automatic TLS

With certificate settings omitted, the first `eegdb serve` creates these files in `<storage.data_dir>/tls/` and subsequent starts reuse them. Offline commands leave TLS files alone.

| File | Purpose |
| --- | --- |
| `ca.crt` | Public CA certificate for clients |
| `server.crt` | Shared HTTPS and TCP certificate |
| `server.key` | Private server key. Keep out of version control. |

Automatic certificates last five years and cover localhost, both loopback addresses, the hostname and assigned global unicast addresses at issuance. The CA signing key stays in memory only during issuance. Missing, corrupt or expired identities block startup. Restore the set from a trusted backup or stop the server, securely move the old directory aside, start again and redistribute the new CA. Use a custom certificate for public DNS names or changing addresses.

Studio discovers a per-port public CA at `~/.eegdb/tls/localhost-<port>.crt` for loopback connections under the same OS account. System trust settings stay unchanged. For another account or host, obtain `ca.crt` through a trusted channel, use a name or IP covered by the certificate, and check `server.allowed_ips`. The example allows local clients only.

```bash
# Optional HTTPS only (server.http_enabled: true)
curl --cacert ./data/tls/ca.crt https://localhost:8080/health
```

## Custom certificates

Supply the certificate chain and matching key together. Missing or mismatched pairs block startup. Clients use system trust or an explicit private CA.

```yaml
server:
  tls_cert_file: /etc/eegdb/fullchain.pem
  tls_key_file: /etc/eegdb/privkey.pem
```

## TLS termination at Nginx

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

Connect Studio to `db.example.org` on TCP port 8443. Use `https://db.example.org` for HTTP clients. For separate hosts, use an isolated trusted network, bind a specific private IP and list the proxy's actual source IP in both lists. Address checks cannot distinguish processes on the same host. Restrict backend access to trusted hosts and users.

[Nginx HTTP headers](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_set_header) · [Nginx stream TLS](https://nginx.org/en/docs/stream/ngx_stream_ssl_module.html)

[Deployment](../deploy/README.md)
