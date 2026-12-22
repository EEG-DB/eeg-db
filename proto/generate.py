"""Generate the server and Studio bindings with the same protoc version."""

import os
import subprocess
import sys
import tempfile
from pathlib import Path

root = Path(__file__).resolve().parent
with tempfile.TemporaryDirectory() as tmp:
    plugin = Path(tmp) / ("protoc-gen-go.exe" if os.name == "nt" else "protoc-gen-go")
    subprocess.run(
        ["go", "build", "-o", plugin, "google.golang.org/protobuf/cmd/protoc-gen-go"],
        cwd=root, check=True,
    )
    subprocess.run(
        [sys.executable, "-m", "grpc_tools.protoc", "-I.",
         f"--plugin=protoc-gen-go={plugin}", "--go_out=paths=source_relative:gen/go",
         "--python_out=.", "eegdb/v1/protocol.proto"],
        cwd=root, check=True,
    )
