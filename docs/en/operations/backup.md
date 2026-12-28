# Backup and recovery

[Documentation](../../../README.en.md#documentation) · [Operations](README.md) · [简体中文](../../zh-CN/operations/backup.md)

Stop the server and choose a protected empty destination. Back up accounts, configuration, certificates, cold storage and audit logs separately. For a rehearsal copy the configuration to `recovery.yaml`, change `storage.data_dir` to an isolated empty root and check all external paths before restoring. Verify every database, assignment, published label and a frozen read before switching.

## Deployment

```bash
./bin/eegdb --config eegdb.yaml database list
./bin/eegdb --config eegdb.yaml backup-all ../lab-backup
```

```bash
./bin/eegdb --config recovery.yaml restore-all ../lab-backup
./bin/eegdb --config recovery.yaml database list
./bin/eegdb --config recovery.yaml --database default check
```

## One database

To restore a single database with its original Catalog use `./bin/eegdb --database sleep backup ../sleep-backup` and `./bin/eegdb --config recovery.yaml --database sleep restore ../sleep-backup`.

Stop the service before offline commands. Use an empty, isolated data root for a deployment restore. Verify every database, the shared registry and a frozen read. Restore accounts, TLS, configuration, audit history and external cold data separately.

[CLI](../manage/README.md) · [Troubleshooting](troubleshooting.md)
