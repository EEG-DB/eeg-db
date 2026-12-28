# Databases, recordings and identities

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/concepts/README.md)

A user can write in sleep while having only read access in eeg. The account ID identifies the actor in audit records independently of the recorded participant.

- A name selects a database. Recreating the name assigns a new persistent identity.
- A Study represents one recording. Save the ID from creation. Channel IDs are local to the study.
- Create separate studies for two nights. Administrators link them through the shared Catalog. Ordinary users see database-scoped pseudonyms.

[Time coordinates](https://github.com/EEG-DB/eegdb-storage/blob/main/docs/en/concepts/data-model.md) · [Registry](../research/people.md)
