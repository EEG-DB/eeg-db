# Python 客户端

[文档目录](../../../README.md#文档目录) · [连接客户端](README.md) · [English](../../en/clients/python.md)

使用 Python 3.10+，从仓库根目录运行。示例加载仓库中的 `protocol_pb2.py`，使用 `google-crc32c` 校验帧。

```bash
python3 -m venv .venv
.venv/bin/python -m pip install -r examples/tcp/python/requirements.txt
.venv/bin/python examples/tcp/python/quickstart.py --user demo --database default
```

[源码](../../../examples/tcp/python/quickstart.py)使用 `struct.pack("<4h", ...)` 准备 8 字节的小端样本。预期输出包含 `verified: [12, 0, -8, 9]`。远端连接时追加 `--host host --port 8081 --ca /path/to/ca.crt`。
