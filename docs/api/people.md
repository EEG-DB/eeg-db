# 人员登记与身份复核 / Identity registration and review

读取单条记录的匿名归属需要本库读取权限。管理身份、查询历史和反查记录需要经过认证的全局管理员。跨库复核前请先理解 [Catalog 作用范围](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/zh-CN/research/people.md)。

## 关联与查询 / Link and look up

以下路径均以 `/api/v1/databases/{databaseID}` 开头。所有身份输入通过 POST 请求体传入，切勿写进 URL。请求示例只使用虚构编号。

- `POST /studies/{studyID}/person` 接收 `{"issuer":"hospital-a/mpi","identifier":"000123","match_hint":"opaque-candidate-key"}`。issuer 表示颁发机构和编号体系，大小写与前导零有意义。使用已核验的标识。仅在明确确认本库 patient_id 的来源和唯一性后才可用 `"use_patient_id":true` 代替 identifier。不要使用文件头里的 Unknown 等占位符。
- 同一 issuer 和 identifier 会关联同一个人，跨库也生效。数据库仅保存标识和匹配线索的带密钥摘要。可选的 match_hint 由授权方提供，建议使用院内生成的候选键。它只在初次登记时写入，不能用于自动合并。请保护整个平台数据库及备份，摘要不能替代权限隔离。
- `GET /studies/{studyID}/person` 返回 study_id、person_id、state 和可能存在的 candidates。管理员可以看到完整登记结果。读写用户可以查询状态和数据库范围的匿名 person_id，不能看到候选人、真实登记标识或跨库历史。状态为 unassigned、linked 或 needs_review。重复关联相同编号具有幂等性，改绑其他编号返回 409。

## 人工复核与纠错 / Review and correct

- `POST /persons/merge` 或 `POST /persons/distinct` 接收 `{"person_id":"...","other_id":"...","reason":"verified in source registry"}`。仅在人工确认后合并。合并保留第一个 ID，返回 merge_id。复核理由请勿包含身份明文。
- `GET /persons/{personID}/history` 查看直接相关的合并及撤销记录。`POST /persons/merges/{mergeID}/undo` 撤销关联。保留原编号的归属，合并期间新关联到原编号的记录也会还原。
- `GET /persons/{personID}/studies` 列出当前库的登记记录 ID。登记历史与推送波形分离，记录删除后仍保留登记历史。
- `POST /studies/{studyID}/person/unlink` 接收 `{"person_id":"当前人员 ID","reason":"录入错误"}`。纠正单条记录误绑时先解除关联，再用已核验编号登记。当前归属不符将返回 409。历史归属和更正理由单独保存。冻结版本保持不变，建议重新检查人员交叉。

上传成功并核验来源身份后再执行登记。TCP 查询使用 `PersonRequest.LOOKUP`。具有本库 `read` 或 `write` 权限即可查询归属，登记、合并、解绑和历史操作仍须具备全局管理员权限。

## English

Mutation endpoints require an authenticated global administrator. Lookup is available to read and write accounts with a database-scoped pseudonym. Scope requests to `/api/v1/databases/{databaseID}`. Register after upload using a verified issuer and identifier in the POST body. Case and leading zeros matter. Use `use_patient_id` only with a verified namespace. An issuer/identifier pair identifies one person across databases. The registry retains keyed digests. An optional opaque match hint supports review at registration and cannot merge people automatically.

Read the assignment to distinguish `unassigned`, `linked` and `needs_review`. Repeating the same link is idempotent. A conflicting assignment returns 409. Mark candidates distinct or merge after manual verification, preserving the first person ID. Keep cleartext identifiers out of reasons and URLs. Inspect history, undo a merge by ID or unlink a misassigned study using its expected person ID and a reason. Study deletion preserves registration history. Recheck frozen datasets after corrections.

Storage scopes shared Catalog assignments by persistent database ID. Use `backup-all` and `restore-all` for coordinated recovery. Keep credentials and TLS material separately.

[HTTP](../API.md) · [TCP](../TCP_PROTOBUF_V1.md#research) · [文档目录 / Guides](../README.md)
