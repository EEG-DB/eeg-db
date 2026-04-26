#!/usr/bin/env python3
"""
EEGDB Python Client Demo

功能：
1. 读取本地 EDF 文件
2. 通过 EEGDB HTTP API 上传数据（创建 Study + 导入 EDF 或手动写入通道数据）
3. 通过 API 查询/下载数据
4. 将下载的数据重新组合成 EDF 文件

使用方式：
    python3 eegdb_client.py --server http://localhost:8080 \
                            --edf input.edf \
                            --study-id demo-study \
                            --output output.edf

依赖：
    pip install pyedflib requests numpy
"""

import argparse
import json
import os
import struct
import sys
import time
from typing import List, Dict, Any, Optional

import numpy as np
import requests


class EEGDBClient:
    """EEGDB HTTP API 客户端"""

    def __init__(self, base_url: str = "http://localhost:8080"):
        self.base_url = base_url.rstrip("/")
        self.session = requests.Session()

    # ------------------------------------------------------------------
    # 健康检查 / 统计
    # ------------------------------------------------------------------
    def health(self) -> dict:
        """健康检查"""
        resp = self.session.get(f"{self.base_url}/health")
        resp.raise_for_status()
        return resp.json()

    def stats(self) -> dict:
        """数据库统计"""
        resp = self.session.get(f"{self.base_url}/api/v1/stats")
        resp.raise_for_status()
        return resp.json()

    # ------------------------------------------------------------------
    # Study 管理
    # ------------------------------------------------------------------
    def create_study(self, study_id: str, name: str, channels: List[dict],
                     attributes: Optional[dict] = None) -> dict:
        """创建研究"""
        payload = {
            "study_id": study_id,
            "name": name,
            "channels": channels,
        }
        if attributes:
            payload["attributes"] = attributes
        resp = self.session.post(
            f"{self.base_url}/api/v1/studies",
            json=payload,
        )
        resp.raise_for_status()
        return resp.json()

    def get_study(self, study_id: str) -> dict:
        """获取研究详情"""
        resp = self.session.get(f"{self.base_url}/api/v1/studies/{study_id}")
        resp.raise_for_status()
        return resp.json()

    def list_studies(self) -> dict:
        """列出所有研究"""
        resp = self.session.get(f"{self.base_url}/api/v1/studies")
        resp.raise_for_status()
        return resp.json()

    def delete_study(self, study_id: str) -> dict:
        """删除研究"""
        resp = self.session.delete(f"{self.base_url}/api/v1/studies/{study_id}")
        resp.raise_for_status()
        return resp.json()

    # ------------------------------------------------------------------
    # EDF 导入 / 导出
    # ------------------------------------------------------------------
    def import_edf(self, study_id: str, edf_path: str,
                   lab: str = "", device_type: str = "", paradigm: str = "") -> dict:
        """导入 EDF 文件到指定 Study"""
        with open(edf_path, "rb") as f:
            files = {"file": (os.path.basename(edf_path), f, "application/octet-stream")}
            data = {}
            if lab:
                data["lab"] = lab
            if device_type:
                data["device_type"] = device_type
            if paradigm:
                data["paradigm"] = paradigm
            resp = self.session.post(
                f"{self.base_url}/api/v1/studies/{study_id}/import",
                files=files,
                data=data,
            )
        resp.raise_for_status()
        return resp.json()

    def export_edf(self, study_id: str, output_path: str):
        """导出 Study 为 EDF 文件"""
        resp = self.session.post(
            f"{self.base_url}/api/v1/studies/{study_id}/export",
            stream=True,
        )
        resp.raise_for_status()
        with open(output_path, "wb") as f:
            for chunk in resp.iter_content(chunk_size=8192):
                if chunk:
                    f.write(chunk)

    # ------------------------------------------------------------------
    # 通道数据操作
    # ------------------------------------------------------------------
    def query_channel(self, study_id: str, channel_id: int,
                      idx_start: Optional[int] = None,
                      idx_end: Optional[int] = None,
                      start_time_us: Optional[int] = None,
                      end_time_us: Optional[int] = None) -> dict:
        """查询通道数据"""
        params: Dict[str, Any] = {}
        if idx_start is not None:
            params["idx_start"] = idx_start
        if idx_end is not None:
            params["idx_end"] = idx_end
        if start_time_us is not None:
            params["start"] = start_time_us
        if end_time_us is not None:
            params["end"] = end_time_us
        resp = self.session.get(
            f"{self.base_url}/api/v1/studies/{study_id}/channels/{channel_id}/data",
            params=params,
        )
        resp.raise_for_status()
        return resp.json()

    def write_sample(self, study_id: str, channel_id: int,
                     sample_index: int, value: int) -> dict:
        """写入单个采样点"""
        payload = {
            "sample_index": sample_index,
            "value": value,
        }
        resp = self.session.post(
            f"{self.base_url}/api/v1/studies/{study_id}/channels/{channel_id}/data",
            json=payload,
        )
        resp.raise_for_status()
        return resp.json()

    def write_batch(self, study_id: str, channel_id: int,
                    start_index: int, values: List[int]) -> dict:
        """批量写入采样点（连续模式）"""
        payload = {
            "start_index": start_index,
            "values": values,
        }
        resp = self.session.post(
            f"{self.base_url}/api/v1/studies/{study_id}/batch?channel={channel_id}",
            json=payload,
        )
        resp.raise_for_status()
        return resp.json()

    def flush(self, study_id: str) -> dict:
        """刷新 MemTable 到磁盘"""
        resp = self.session.post(
            f"{self.base_url}/api/v1/studies/{study_id}/flush"
        )
        resp.raise_for_status()
        return resp.json()


# ====================================================================
# EDF 读写辅助函数
# ====================================================================

def read_edf(edf_path: str) -> dict:
    """
    读取 EDF 文件，返回包含 header 和 signals 的字典。
    使用 pyedflib 库。
    """
    import pyedflib

    f = pyedflib.EdfReader(edf_path)
    try:
        n_signals = f.signals_in_file
        n_records = f.datarecords_in_file
        duration = f.datarecord_duration  # 秒（浮点）

        signals = []
        for i in range(n_signals):
            sig = {
                "label": f.getLabel(i).strip(),
                "sample_rate": f.getSampleFrequency(i),
                "physical_dimension": f.getPhysicalDimension(i).strip(),
                "physical_min": f.getPhysicalMinimum(i),
                "physical_max": f.getPhysicalMaximum(i),
                "digital_min": f.getDigitalMinimum(i),
                "digital_max": f.getDigitalMaximum(i),
                "transducer": f.getTransducer(i).strip(),
                "prefilter": f.getPrefilter(i).strip(),
                "samples_per_record": f.getNSamples()[i],
                "data": f.readSignal(i),
            }
            signals.append(sig)

        header = {
            "patient_id": f.getPatientCode().strip(),
            "recording_id": f.getRecordingAdditional().strip(),
            "startdate": f.getStartdatetime(),
            "datarecord_duration": duration,
            "datarecords_in_file": n_records,
        }
    finally:
        f.close()

    return {"header": header, "signals": signals}


def write_edf(output_path: str, signals: List[dict], header: dict):
    """
    将信号数据写入 EDF 文件。
    signals: 每个元素包含 label, sample_rate, data, physical_min, physical_max 等
    header: 包含 patient_id, recording_id, startdate 等
    """
    import pyedflib
    from datetime import datetime

    n_signals = len(signals)
    if n_signals == 0:
        raise ValueError("No signals to write")

    # 确定 samples_per_record（取整）
    # EDF 要求每个 data record 的持续时间相同，这里统一用 1 秒
    record_duration = 1  # 秒
    samples_per_record = [int(round(s["sample_rate"] * record_duration)) for s in signals]

    writer = pyedflib.EdfWriter(output_path, n_channels=n_signals, file_type=pyedflib.FILETYPE_EDFPLUS)
    try:
        # 设置文件头信息
        file_header = {
            "technician": "",
            "recording_additional": header.get("recording_id", ""),
            "patientname": "",
            "patient_additional": "",
            "patientcode": header.get("patient_id", ""),
            "equipment": "",
            "admincode": "",
            "gender": "",
            "sex": "",
            "startdate": header.get("startdate") or datetime.now(),
            "birthdate": "",
        }
        writer.setHeader(file_header)

        # 设置通道信息
        channel_info = []
        data_buffers = []
        for i, sig in enumerate(signals):
            # 将数据缩放到 digital 范围
            phys_min = sig.get("physical_min", float(np.min(sig["data"])))
            phys_max = sig.get("physical_max", float(np.max(sig["data"])))
            dig_min = sig.get("digital_min", -32768)
            dig_max = sig.get("digital_max", 32767)

            ch_dict = {
                "label": sig["label"][:16].ljust(16),
                "dimension": sig.get("physical_dimension", "uV")[:8].ljust(8),
                "sample_frequency": samples_per_record[i],
                "physical_min": phys_min,
                "physical_max": phys_max,
                "digital_min": dig_min,
                "digital_max": dig_max,
                "transducer": sig.get("transducer", "")[:80].ljust(80),
                "prefilter": sig.get("prefilter", "")[:80].ljust(80),
            }
            channel_info.append(ch_dict)
            data_buffers.append(sig["data"].astype(np.float64))

        writer.setSignalHeaders(channel_info)
        writer.writeSamples(data_buffers)
    finally:
        writer.close()


# ====================================================================
# 主流程
# ====================================================================

def upload_edf_via_import(client: EEGDBClient, study_id: str, edf_path: str,
                          lab: str = "", paradigm: str = "") -> dict:
    """
    方式一：通过 /import 接口直接上传 EDF 文件（服务器端解析导入）
    """
    print(f"[Upload] Importing EDF '{edf_path}' -> study '{study_id}' ...")
    study = client.import_edf(study_id, edf_path, lab=lab, paradigm=paradigm)
    print(f"[Upload] Import OK. channels={len(study.get('channels', []))}, "
          f"num_samples={study.get('num_samples', 'N/A')}")
    return study


def upload_edf_via_api(client: EEGDBClient, study_id: str, edf_data: dict) -> dict:
    """
    方式二：手动创建 Study，然后通过 API 逐通道写入采样数据。
    这种方式更灵活，可以验证 API 的 write_batch 接口。
    """
    signals = edf_data["signals"]
    header = edf_data["header"]

    # 构建 ChannelDef
    channels = []
    for i, sig in enumerate(signals):
        scale_factor = 1.0
        offset = 0.0
        if sig["digital_max"] != sig["digital_min"]:
            scale_factor = (sig["physical_max"] - sig["physical_min"]) / (
                sig["digital_max"] - sig["digital_min"]
            )
            offset = sig["physical_min"] - scale_factor * sig["digital_min"]

        ch = {
            "label": sig["label"],
            "type": "EEG",
            "unit": sig["physical_dimension"],
            "channel_id": i,
            "data_type": 0x01,  # ADC_RAW_INT16
            "sample_rate": sig["sample_rate"],
            "physical_min": sig["physical_min"],
            "physical_max": sig["physical_max"],
            "digital_min": sig["digital_min"],
            "digital_max": sig["digital_max"],
            "scale_factor": scale_factor,
            "offset": offset,
            "transducer": sig.get("transducer", ""),
            "prefilter": sig.get("prefilter", ""),
        }
        channels.append(ch)

    # 创建 Study
    print(f"[Upload] Creating study '{study_id}' with {len(channels)} channels ...")
    study = client.create_study(
        study_id=study_id,
        name=study_id,
        channels=channels,
        attributes={"paradigm": "imported_via_api", "lab": "python_client"},
    )

    # 逐通道写入数据（分批，避免单次请求过大）
    batch_size = 4096  # 每批写入采样点数
    for ch_idx, sig in enumerate(signals):
        data = sig["data"]
        # 将浮点物理值转回 digital int16
        phys_min, phys_max = sig["physical_min"], sig["physical_max"]
        dig_min, dig_max = sig["digital_min"], sig["digital_max"]
        if phys_max == phys_min:
            digital = np.zeros_like(data, dtype=np.int16)
        else:
            digital = ((data - phys_min) / (phys_max - phys_min) * (dig_max - dig_min) + dig_min)
            digital = np.clip(digital, dig_min, dig_max).astype(np.int16)

        total = len(digital)
        print(f"[Upload] Writing channel {ch_idx} ({sig['label']}): {total} samples ...")
        written = 0
        start_idx = 0
        while start_idx < total:
            end_idx = min(start_idx + batch_size, total)
            batch = digital[start_idx:end_idx].tolist()
            resp = client.write_batch(study_id, ch_idx, start_idx, batch)
            written += resp.get("written", len(batch))
            start_idx = end_idx
        print(f"[Upload] Channel {ch_idx} written: {written}/{total}")

    # 刷新到磁盘
    print(f"[Upload] Flushing study '{study_id}' ...")
    client.flush(study_id)
    print(f"[Upload] Done.")
    return study


def download_and_rebuild_edf(client: EEGDBClient, study_id: str, output_path: str):
    """
    从 API 下载 Study 的通道数据，并重新组合成 EDF 文件。
    """
    print(f"[Download] Fetching study '{study_id}' ...")
    study = client.get_study(study_id)
    channels = study.get("channels", [])
    if not channels:
        raise ValueError("Study has no channels")

    signals = []
    for ch in channels:
        ch_id = ch["channel_id"]
        label = ch["label"]
        print(f"[Download] Querying channel {ch_id} ({label}) ...")
        data_resp = client.query_channel(study_id, ch_id)
        samples = data_resp.get("samples", [])
        sample_count = data_resp.get("sample_count", len(samples))
        print(f"[Download] Channel {ch_id}: {sample_count} samples received")

        # 将 digital int16 转回物理值
        digital = np.array(samples, dtype=np.int16)
        phys_min = ch.get("physical_min", -32768.0)
        phys_max = ch.get("physical_max", 32767.0)
        dig_min = ch.get("digital_min", -32768)
        dig_max = ch.get("digital_max", 32767)

        if dig_max == dig_min:
            physical = np.zeros_like(digital, dtype=np.float64)
        else:
            scale = (phys_max - phys_min) / (dig_max - dig_min)
            offset = phys_min - scale * dig_min
            physical = digital.astype(np.float64) * scale + offset

        sig = {
            "label": label,
            "sample_rate": ch.get("sample_rate", 256.0),
            "physical_dimension": ch.get("unit", "uV"),
            "physical_min": phys_min,
            "physical_max": phys_max,
            "digital_min": dig_min,
            "digital_max": dig_max,
            "transducer": ch.get("transducer", ""),
            "prefilter": ch.get("prefilter", ""),
            "data": physical,
        }
        signals.append(sig)

    # 构建 header
    header = {
        "patient_id": study.get("patient_id", ""),
        "recording_id": study_id,
        "startdate": None,
    }

    print(f"[Download] Writing EDF to '{output_path}' ...")
    write_edf(output_path, signals, header)
    print(f"[Download] EDF saved: {output_path}")


def compare_edf(path1: str, path2: str, tolerance: float = 1e-3) -> bool:
    """
    比较两个 EDF 文件的内容是否一致（在容差范围内）。
    """
    print(f"[Compare] Comparing '{path1}' vs '{path2}' ...")
    d1 = read_edf(path1)
    d2 = read_edf(path2)

    sigs1 = d1["signals"]
    sigs2 = d2["signals"]

    if len(sigs1) != len(sigs2):
        print(f"[Compare] FAIL: channel count mismatch ({len(sigs1)} vs {len(sigs2)})")
        return False

    all_ok = True
    for i, (s1, s2) in enumerate(zip(sigs1, sigs2)):
        if s1["label"] != s2["label"]:
            print(f"[Compare] Channel {i}: label mismatch '{s1['label']}' vs '{s2['label']}'")
            all_ok = False
            continue
        if len(s1["data"]) != len(s2["data"]):
            print(f"[Compare] Channel {i}: sample count mismatch {len(s1['data'])} vs {len(s2['data'])}")
            all_ok = False
            continue
        diff = np.max(np.abs(s1["data"] - s2["data"]))
        if diff > tolerance:
            print(f"[Compare] Channel {i} ({s1['label']}): max diff = {diff:.6f} > tolerance {tolerance}")
            all_ok = False
        else:
            print(f"[Compare] Channel {i} ({s1['label']}): OK (max diff = {diff:.6f})")

    if all_ok:
        print("[Compare] All channels match!")
    else:
        print("[Compare] Some channels differ.")
    return all_ok


def generate_test_edf(output_path: str, n_channels: int = 4,
                      sample_rate: float = 256.0, duration_sec: float = 2.0):
    """
    生成一个简单的测试 EDF 文件。
    """
    import pyedflib

    n_samples = int(sample_rate * duration_sec)
    record_duration = 1  # 秒
    samples_per_record = int(sample_rate * record_duration)
    n_records = int(np.ceil(n_samples / samples_per_record))

    writer = pyedflib.EdfWriter(output_path, n_channels=n_channels, file_type=pyedflib.FILETYPE_EDFPLUS)
    try:
        signals = []
        data_buffers = []
        for ch in range(n_channels):
            # 生成简单正弦波
            t = np.arange(n_samples) / sample_rate
            freq = 2.0 + ch * 0.5  # 每个通道不同频率
            data = np.sin(2 * np.pi * freq * t) * 100.0  # uV 级别

            sig = {
                "label": f"Ch{ch:02d}",
                "dimension": "uV",
                "sample_frequency": samples_per_record,
                "physical_min": -200.0,
                "physical_max": 200.0,
                "digital_min": -32768,
                "digital_max": 32767,
                "transducer": "",
                "prefilter": "",
            }
            signals.append(sig)
            data_buffers.append(data.astype(np.float64))

        writer.setSignalHeaders(signals)
        writer.writeSamples(data_buffers)
    finally:
        writer.close()

    print(f"[Gen] Test EDF generated: {output_path}")
    print(f"[Gen]   channels={n_channels}, sample_rate={sample_rate}, duration={duration_sec}s, samples={n_samples}")


def main():
    parser = argparse.ArgumentParser(description="EEGDB Python Client Demo")
    parser.add_argument("--server", default="http://localhost:8080", help="EEGDB server URL")
    parser.add_argument("--edf", required=True, help="Input EDF file path (or use --gen-test to generate one)")
    parser.add_argument("--study-id", default="python-demo", help="Study ID")
    parser.add_argument("--output", default="downloaded.edf", help="Output EDF file path")
    parser.add_argument("--gen-test", action="store_true", help="Generate a test EDF file instead of reading --edf")
    parser.add_argument("--method", choices=["import", "api"], default="api",
                        help="Upload method: 'import' uses server-side EDF import, 'api' uses manual batch write")
    parser.add_argument("--delete-after", action="store_true", help="Delete study after download")
    parser.add_argument("--compare", action="store_true", help="Compare original and downloaded EDF")
    args = parser.parse_args()

    client = EEGDBClient(args.server)

    # 健康检查
    try:
        health = client.health()
        print(f"[Info] Server health: {health}")
    except requests.exceptions.ConnectionError as e:
        print(f"[Error] Cannot connect to server {args.server}: {e}")
        sys.exit(1)

    # 生成或读取 EDF
    if args.gen_test:
        generate_test_edf(args.edf)

    if not os.path.exists(args.edf):
        print(f"[Error] EDF file not found: {args.edf}")
        sys.exit(1)

    edf_data = read_edf(args.edf)
    print(f"[Info] Input EDF: {len(edf_data['signals'])} channels, "
          f"{edf_data['header']['datarecords_in_file']} records")

    # 上传
    if args.method == "import":
        upload_edf_via_import(client, args.study_id, args.edf)
    else:
        upload_edf_via_api(client, args.study_id, edf_data)

    # 下载并重建 EDF
    download_and_rebuild_edf(client, args.study_id, args.output)

    # 比较
    if args.compare:
        compare_edf(args.edf, args.output)

    # 清理
    if args.delete_after:
        print(f"[Cleanup] Deleting study '{args.study_id}' ...")
        client.delete_study(args.study_id)
        print("[Cleanup] Done.")

    print("[Done] All operations completed successfully.")


if __name__ == "__main__":
    main()
