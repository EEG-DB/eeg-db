# Python client

[Documentation](../../../README.en.md#documentation) · [Connect a client](README.md) · [简体中文](../../zh-CN/clients/python.md)

Run from the project root with Python 3.10+. The example loads the checked-in `protocol_pb2.py` and verifies frames with `google-crc32c`.

```bash
python3 -m venv .venv
.venv/bin/python -m pip install -r examples/tcp/python/requirements.txt
.venv/bin/python examples/tcp/python/quickstart.py --user demo --database default
```

The [source](../../../examples/tcp/python/quickstart.py) packs eight little-endian bytes with `struct.pack("<4h", ...)`. Expect `verified: [12, 0, -8, 9]`. For remote use add `--host host --port 8081 --ca /path/to/ca.crt`.
