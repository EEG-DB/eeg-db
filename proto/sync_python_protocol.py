#!/usr/bin/env python3
"""Synchronize committed Protobuf v1 artifacts with the Python client."""

from __future__ import annotations

import argparse
import shutil
import sys
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
ARTIFACTS = (
    (
        Path("proto/eegdb/v1/protocol_pb2.py"),
        Path("eegdb_client/protocol/v1/protocol_pb2.py"),
    ),
    (
        Path("tests/testdata/tcp_protobuf_v1/frames.json"),
        Path("tests/fixtures/tcp_protobuf_v1_frames.json"),
    ),
)


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description="Synchronize EEGDB Protobuf v1 artifacts to eegdb_client_py."
    )
    parser.add_argument(
        "--client-dir",
        type=Path,
        default=ROOT.parent / "eegdb_client_py",
        help="path to the Python client checkout (default: sibling eegdb_client_py)",
    )
    parser.add_argument(
        "--check",
        action="store_true",
        help="report stale or missing artifacts without modifying the client",
    )
    return parser.parse_args()


def same_content(source: Path, target: Path) -> bool:
    return target.is_file() and source.read_bytes() == target.read_bytes()


def main() -> int:
    args = parse_args()
    client_dir = args.client_dir.resolve()
    failures: list[str] = []

    if not client_dir.is_dir():
        print(f"Python client directory does not exist: {client_dir}", file=sys.stderr)
        return 2

    for source_relative, target_relative in ARTIFACTS:
        source = ROOT / source_relative
        target = client_dir / target_relative
        if not source.is_file():
            failures.append(f"source artifact is missing: {source}")
            continue
        if same_content(source, target):
            print(f"current: {target_relative}")
            continue
        if args.check:
            failures.append(f"stale or missing: {target}")
            continue
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(source, target)
        print(f"updated: {target_relative}")

    if failures:
        for failure in failures:
            print(failure, file=sys.stderr)
        if args.check:
            print(
                "Run make sync-python-protocol after regenerating the artifacts.",
                file=sys.stderr,
            )
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
