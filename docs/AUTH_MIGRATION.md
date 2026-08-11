# 账户认证迁移说明

旧版 API token、HTTP nonce/proof 和 TCP challenge-response 已删除。升级后，旧
`EEGDB-Proof` 请求、旧 `AuthRequest.token_name/proof` 消息以及 `eegdb token ...`
命令都会失效，不提供兼容期。

## 升级步骤

1. 停止旧服务并备份整个 `storage.data_dir`。
2. 配置 TLS 证书，并设置短期访问 token 有效期：

   ```yaml
   server:
     tls_cert_file: ./tls.crt
     tls_key_file: ./tls.key
   auth:
     enabled: true
     access_token_ttl: 15m
   ```

3. 使用新二进制离线创建进程管理员账户，以及每个数据库的管理员账户：

   ```bash
   printf '%s\n' 'PROCESS_PASSWORD' | eegdb user create process-admin --role admin --password-stdin --config eegdb.yaml
   printf '%s\n' 'DATABASE_PASSWORD' | eegdb --database default user create default-admin --role admin --password-stdin --config eegdb.yaml
   ```

4. 为应用分别创建 `read` 或 `write` 数据库账户，更新客户端为 HTTPS 登录 +
   Bearer token；TCP 客户端必须使用 TLS，并把 HTTPS 登录返回的 token 放入
   `AuthRequest.access_token`。
5. 启动服务。认证开启时，服务会拒绝在进程作用域或任一数据库缺少有效管理员
   账户的情况下启动。

## 数据处理

升级会为已有 SQLite 元数据库补建 `users` 和 `auth_settings`。旧安装中已经存在的
`api_tokens` 表不会再被读取、写入或新建；它仅作为不可用的历史数据留在旧数据库
文件中。确认所有客户端迁移并完成备份后，可在维护窗口自行删除该表。

每个数据库和进程作用域拥有独立账户表与签名密钥，因此访问 token 不能跨数据库
或跨进程作用域使用。禁用账户会立即使它签发的现有 token 失效；系统也拒绝禁用
最后一个有效管理员账户。
