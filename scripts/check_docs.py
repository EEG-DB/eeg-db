"""Verify local Markdown links, navigation and examples."""
import argparse
import json
import os
from pathlib import Path
import re
import secrets
import socket
import subprocess
from tempfile import TemporaryDirectory
import sys
import time
from urllib.parse import unquote, urlsplit

ROOT = Path(__file__).resolve().parents[1]
DOCS = ROOT / "docs"
FENCE = re.compile(r"^```(\w*)\n(.*?)^```[ \t]*$", re.M | re.S)


def check_links():
    files = [
        *ROOT.glob("README*.md"),
        *DOCS.rglob("*.md"),
        *(ROOT / "tests").rglob("README*.md"),
        *(ROOT / "internal").rglob("README*.md"),
    ]
    for path in files:
        source = FENCE.sub("", path.read_text())
        if DOCS / "en" in path.parents or path.name == "README.en.md":
            if re.search("[一-龥]", source.replace("[简体中文]", "")):
                raise SystemExit(f"Unexpected Chinese text in {path}")
        for lang, code in FENCE.findall(path.read_text()):
            if lang == "json":
                json.loads(code)
            if lang == "bash":
                subprocess.run(["bash", "-n"], input=code, text=True, check=True)
        for link in re.findall(r"\]\(([^)]+)\)", source):
            url = urlsplit(link)
            # Resolve sibling repositories when the workspace contains them.
            github = re.fullmatch(r"/EEG-DB/([A-Za-z0-9.-]+)/(?:blob|tree)/main/(.+)", url.path)
            if url.netloc == "github.com" and github:
                sibling = ROOT.parent / github[1]
                if (sibling / ".git").exists() and not (sibling / github[2]).exists():
                    raise SystemExit(f"{path}: missing sibling target {link}")
            if url.scheme or url.netloc:
                continue
            dest = path.parent / unquote(url.path) if url.path else path
            if not dest.exists():
                raise SystemExit(f"{path}: missing {link}")
            if url.fragment and dest.suffix == ".md":
                body = FENCE.sub("", dest.read_text())
                ids = set(re.findall(r'<a id="([^"]+)"', body))
                for title in re.findall(r"^#+ (.+)$", body, re.M):
                    ids.add(re.sub(r"[^\w -]", "", title.lower()).replace(" ", "-"))
                if unquote(url.fragment) not in ids:
                    raise SystemExit(f"{path}: missing anchor in {link}")
    print(f"Local links checked in {len(files)} files")


def check_navigation(path, other):
    body = path.read_text()
    switch = Path(os.path.relpath(other, path.parent)).as_posix()
    if f"]({switch})" not in body:
        raise SystemExit(f"Missing language switch in {path}")
    if path.parent == ROOT:
        return body
    # Chapter indexes belong to their parent index. Other pages belong to their chapter.
    parent = path.parent.parent if path.name == "README.md" else path.parent
    index = parent / "README.md"
    if parent in (DOCS / "en", DOCS / "zh-CN"):
        index = ROOT / ("README.en.md" if parent.name == "en" else "README.md")
    link = path.relative_to(index.parent).as_posix()
    if not index.exists() or f"]({link})" not in FENCE.sub("", index.read_text()):
        raise SystemExit(f"Missing navigation link to {link} in {index}")
    return body


def check_translations():
    en, zh = DOCS / "en", DOCS / "zh-CN"
    pages = {p.relative_to(en) for p in en.rglob("*.md")}
    missing = pages ^ {p.relative_to(zh) for p in zh.rglob("*.md")}
    if missing:
        raise SystemExit(f"Unpaired documents: {sorted(map(str, missing))}")
    for rel in [Path("README.md"), *sorted(pages)]:
        names = rel.parent.parts if rel.name == "README.md" else (*rel.parent.parts, rel.stem)
        for name in names:
            if not re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", name):
                raise SystemExit(f"Use lowercase names with hyphens: {rel}")
        if rel == Path("README.md"):
            english, chinese = ROOT / "README.en.md", ROOT / "README.md"
        else:
            english, chinese = en / rel, zh / rel
        a = check_navigation(english, chinese)
        b = check_navigation(chinese, english)
        if FENCE.findall(a) != FENCE.findall(b):
            raise SystemExit(f"Divergent examples in {rel}")
    print(f"{len(pages) + 1} bilingual page pairs checked")


def check_api():
    paths = json.loads((DOCS / "swagger.json").read_text())["paths"]
    routes = {(method.upper(), path) for path, methods in paths.items() for method in methods
              if method in {"get", "post", "put", "patch", "delete", "head", "options"}}
    proto = (ROOT / "proto/eegdb/v1/protocol.proto").read_text()
    body = proto.split("message Envelope {", 1)[1].split("oneof body {", 1)[1].split("}", 1)[0]
    tags = set(re.findall(r"(\w+)\s+(\w+)\s*=\s*(\d+)", body))
    for language in ("zh-CN", "en"):
        reference = DOCS / language / "reference"
        http = (reference / "http-api.md").read_text()
        documented = set()
        for method, path in re.findall(r"^\| ([A-Z]+) \| `(/[^`]+)`", http, re.M):
            if not path.startswith("/api/") and path not in ("/metrics", "/health"):
                path = "/api/v1/databases/{databaseID}" + path
            documented.add((method, path))
        if documented != routes:
            raise SystemExit(f"{language} HTTP route mismatch: {documented ^ routes}")
        tcp = (reference / "tcp-protobuf.md").read_text()
        fields = {(message, name, tag) for tag, name, message in re.findall(
            r"^\| (\d+) \| `(\w+)` \| `(\w+)`", tcp, re.M)}
        if not tags or fields != tags:
            raise SystemExit(f"{language} Envelope mismatch: {fields ^ tags}")
    print(f"{len(routes)} HTTP routes and {len(tags)} Envelope fields checked")


def run_example():
    """Run TCP and HTTPS examples against a disposable local server."""
    body = (DOCS / "en/reference/http-api.md").read_text()
    demo, = [code for lang, code in FENCE.findall(body)
             if lang == "bash" and "auth/login" in code]
    with TemporaryDirectory() as tmp:
        work = Path(tmp)
        binary = work / "eegdb"
        subprocess.run(["go", "build", "-o", binary, "./cmd/eegdb"], cwd=ROOT, check=True)
        go_client = work / "client"
        subprocess.run(["go", "build", "-o", go_client, "./examples/tcp/go"], cwd=ROOT, check=True)
        with socket.socket() as sock, socket.socket() as tcp:
            tcp.bind(("127.0.0.1", 0))
            tcp_port = tcp.getsockname()[1]
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        config = (ROOT / "config.example.yaml").read_text()
        config = config.replace("http_enabled: false", "http_enabled: true")
        config = config.replace("tcp_port: 8081", f"tcp_port: {tcp_port}")
        config = config.replace("http_port: 8080", f"http_port: {port}")
        (work / "eegdb.yaml").write_text(config)
        env = dict(os.environ, HOME=tmp, NO_PROXY="localhost,127.0.0.1")
        env.pop("EEGDB_CONFIG", None)
        password = secrets.token_hex(20)
        subprocess.run([binary, "user", "create", "docadmin", "--password-stdin"],
                       input=password + "\n", cwd=tmp, env=env, text=True, check=True)
        server = subprocess.Popen([binary, "serve"], cwd=tmp, env=env)
        try:
            for _ in range(100):
                if server.poll() is not None:
                    raise SystemExit("Example server exited during startup")
                health = subprocess.run(
                    ["curl", "-fs", "--max-time", "1", "--cacert", "data/tls/ca.crt",
                     f"https://localhost:{port}/health"], cwd=tmp, env=env, capture_output=True)
                if health.returncode == 0 and json.loads(health.stdout)["status"] == "ok":
                    break
                time.sleep(0.1)
            else:
                raise SystemExit("Example server did not become ready")
            for command in (
                [go_client, "-user", "docadmin", "-addr", f"localhost:{tcp_port}"],
                [sys.executable, ROOT / "examples/tcp/python/quickstart.py",
                 "--user", "docadmin", "--port", str(tcp_port)],
            ):
                subprocess.run(command, cwd=tmp, env=env, text=True, input=password + "\n",
                               timeout=30, check=True)
            print("Go and Python TCP round trips passed")
            result = subprocess.run(
                ["bash", "-c", demo.replace("localhost:8080", f"localhost:{port}")],
                cwd=tmp, env=env, text=True, input=f"docadmin\n{password}\n",
                stdout=subprocess.PIPE, timeout=30, check=True)
            write, read, logout = map(json.loads, result.stdout.strip().splitlines())
            if (write["written"] != 4 or read["samples"] != [12, 0, -8, 9]
                    or read["spans"] != [{"start": 0, "end": 4}]
                    or logout["status"] != "logged_out"):
                raise SystemExit("Unexpected response from the HTTP example")
            print("HTTPS round trip passed")
        finally:
            server.terminate()
            try:
                server.wait(timeout=10)
            except subprocess.TimeoutExpired:
                server.kill()
                server.wait()



if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--examples", action="store_true", help="exercise the local HTTPS example")
    args = parser.parse_args()
    check_links()
    check_translations()
    check_api()
    if args.examples:
        run_example()
