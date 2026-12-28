# Offline CLI

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/manage/README.md)

Stop any process holding this directory. Run from the server working directory. The database selection order is `--database`, `EEGDB_DATABASE`, then `default`. Deployment commands operate on the whole instance.

## Create a database

```bash
./bin/eegdb database list
./bin/eegdb database create sleep
./bin/eegdb --database sleep check
```

| Arguments | Behavior |
| --- | --- |
| `[--config FILE] serve` | Start the service. The default command also serves. |
| `user create ADMIN_NAME --password-stdin` | Provide the initial password on protected stdin. |
| `user reset-password USERNAME [--password-stdin]` | Reset a password offline. |
| `--database sleep query --study ID --channel C3` | Query by study and label. Inspect the count and endpoints. |
| `--database sleep check` | Check studies and files. |
| `--database sleep backup DEST`, `--database sleep restore SOURCE` | Keep the original Catalog binding. |
| `backup-all DEST`, `restore-all SOURCE` | Include the shared registry and all databases. |
| `database delete NAME` | Verify backups first. The default database is protected. A recreated name gets a new identity. |

Offline commands open the configured data directory. Stop its owner first. Use the same configuration for inspection and backup. Confirm the selected database and check the restore target separately before destructive operations.

[Source](../../../cmd/eegdb/cli.go)
