#!/usr/bin/env python3
"""
Minimal PyTorch Dataset over EEGDB HTTP API.

Fetches fixed-size windows via query_channel_numpy and yields tensors for training.

Usage:
    pip install torch numpy requests
    python3 pytorch_chunk_dataset.py --server http://localhost:8080 --study-id <id> --channel 0

Requires a running EEGDB server with data in the target study.
"""

from __future__ import annotations

import argparse
from typing import Iterator, Optional, Tuple

import numpy as np

try:
    import torch
    from torch.utils.data import Dataset, DataLoader
except ImportError as exc:
    raise SystemExit("Install PyTorch: pip install torch") from exc

from eegdb_client import EEGDBClient


class EEGChunkDataset(Dataset):
    """Sliding-window dataset over one EEG channel."""

    def __init__(
        self,
        client: EEGDBClient,
        study_id: str,
        channel_id: int,
        window_samples: int,
        stride: int,
        physical: bool = True,
        max_windows: Optional[int] = None,
    ):
        self.client = client
        self.study_id = study_id
        self.channel_id = channel_id
        self.window = window_samples
        self.stride = stride
        self.physical = physical

        study = client.get_study(study_id)
        ch = next(c for c in study["channels"] if c["channel_id"] == channel_id)
        self.sample_rate = float(ch.get("sample_rate", 256))

        meta = client.query_channel(study_id, channel_id, idx_start=0, idx_end=0)
        self.total_samples = int(meta.get("sample_count", 0))
        if self.total_samples < window_samples:
            raise ValueError(
                f"channel has {self.total_samples} samples, need at least {window_samples}"
            )

        n = 1 + (self.total_samples - window_samples) // stride
        self.num_windows = n if max_windows is None else min(n, max_windows)

    def __len__(self) -> int:
        return self.num_windows

    def __getitem__(self, index: int) -> Tuple[torch.Tensor, float]:
        if index < 0 or index >= self.num_windows:
            raise IndexError(index)
        start = index * self.stride
        end = start + self.window
        arr = self.client.query_channel_numpy(
            self.study_id,
            self.channel_id,
            idx_start=start,
            idx_end=end - 1,
            physical=self.physical,
        )
        x = torch.from_numpy(np.asarray(arr, dtype=np.float32))
        return x, self.sample_rate


def iter_batches(
    client: EEGDBClient,
    study_id: str,
    channel_id: int,
    window_samples: int,
    stride: int,
    batch_size: int = 4,
) -> Iterator[torch.Tensor]:
    """Convenience DataLoader wrapper."""
    ds = EEGChunkDataset(client, study_id, channel_id, window_samples, stride)
    loader = DataLoader(ds, batch_size=batch_size, shuffle=True)
    for batch, _ in loader:
        yield batch


def main() -> None:
    parser = argparse.ArgumentParser(description="EEGDB PyTorch chunk demo")
    parser.add_argument("--server", default="http://localhost:8080")
    parser.add_argument("--study-id", required=True)
    parser.add_argument("--channel", type=int, default=0)
    parser.add_argument("--window", type=int, default=512)
    parser.add_argument("--stride", type=int, default=256)
    parser.add_argument("--batch-size", type=int, default=2)
    args = parser.parse_args()

    client = EEGDBClient(args.server)
    ds = EEGChunkDataset(
        client, args.study_id, args.channel, args.window, args.stride, max_windows=8
    )
    loader = DataLoader(ds, batch_size=args.batch_size, shuffle=False)
    for i, (batch, rate) in enumerate(loader):
        print(f"batch {i}: shape={tuple(batch.shape)} sample_rate={rate[0].item():.1f} Hz")


if __name__ == "__main__":
    main()
