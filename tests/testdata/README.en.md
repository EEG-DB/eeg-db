# Synthetic fixtures

[简体中文](README.md)

Run `make test-fixtures` at the repository root. Import the generated recordings in Studio to check channel counts, duration and sample type. TCP framing has separate byte fixtures.

| File | Content |
| --- | --- |
| `sample.edf` | EDF+, INT16, 4 × 200 Hz, 60 s |
| `sample.bdf` | BDF+, INT24, 4 × 200 Hz, 60 s |
| `sample_misnamed.edf` | BDF+, 10 s, mismatched extension |


[Protocol fixtures](tcp_protobuf_v1/README.en.md)
