# Grant access to an annotator

[Documentation](../../../README.en.md#documentation) · [Security](README.md) · [简体中文](../../zh-CN/security/access.md)

Sign in as an administrator. POST `{"username":"scorer","password":"<unique password>","is_admin":false}` to `/api/v1/admin/users`. Choose a 3–64 character ASCII username with letters, numbers, dots, underscores or hyphens. Use a password of 12–1024 UTF-8 bytes. List users with GET, then PUT `{"permission":"write"}` to `/api/v1/admin/users/{userID}/permissions/{databaseID}`. Test with a separate login. DELETE the grant to revoke it. List sessions at `/api/v1/admin/users/{userID}/sessions` and DELETE `/api/v1/admin/sessions/{sessionID}` for immediate termination.

## Provision

| Action | Grant | Restrictions |
| --- | --- | --- |
| Read samples, duplicates, snapshots and visible labels | read | Authorized databases only |
| Look up an assignment | read | Database pseudonym and state only for ordinary users |
| Write samples, publish labels and freeze | write | Ownership and dataset checks apply |
| Submit, review and publish consensus | write | Task roles and stages apply |
| Manage identities, history or accounts | Global administrator | Authenticate and keep identifiers out of reasons |

## Sessions

Global accounts receive per-database read or write grants. Identity changes require the global administrator. Draft ownership and task roles apply even to authorized users. Keep database and backup files private since local file access bypasses network permissions.

[People](../research/people.md) · [Reviews](../research/annotations.md)
