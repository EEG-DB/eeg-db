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

3. 使用新二进制离线创建至少一个全局管理员账户：

   ```bash
   printf '%s\n' 'ADMIN_PASSWORD' | eegdb user create admin --role admin --password-stdin --config eegdb.yaml
   ```

4. 为应用创建全局普通账户，并按数据库授予 `read` 或 `write`：

   ```bash
   printf '%s\n' 'APP_PASSWORD' | eegdb user create app --role user --password-stdin --config eegdb.yaml
   eegdb --database default user grant USER_ID --role read --config eegdb.yaml
   eegdb --database research user grant USER_ID --role write --config eegdb.yaml
   ```

   更新客户端为 HTTPS `/api/v1/auth/login` 登录 + Bearer token；TCP 客户端必须使用
   TLS，并把 HTTPS 登录返回的 token 放入 `AuthRequest.access_token`。
5. 启动服务。认证开启时，服务会拒绝在没有有效全局管理员账户的情况下启动。

## 数据处理

原 `<storage.data_dir>/process` 账户目录会自动迁移为 `<storage.data_dir>/accounts`，
其中的管理员账户作为全局管理员继续使用；原 read/write 账户会迁移为没有数据库授权
的普通用户。旧数据库元数据中的
`users`、`auth_settings` 和 `api_tokens` 不再读取、写入或新建；其中的数据库账户不会
自动合并，以避免不同数据库同名账户发生冲突。需要保留的数据库账户应使用全局
`eegdb user create` 重新创建，再用 `user grant` 恢复逐库权限。确认迁移并完成备份后，
可在维护窗口删除这些历史表。

升级会拒绝旧作用域 token；所有客户端必须通过全局登录端点重新取得 token。普通用户
权限按数据库动态查询，grant/revoke 会立即影响已有 token。禁用账户会立即使它签发的
现有 token 失效；系统拒绝禁用最后一个有效管理员账户。
