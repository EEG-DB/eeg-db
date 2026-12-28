"""Create and read a four-sample Study over TLS TCP."""
import argparse
import getpass
from pathlib import Path
import socket
import ssl
import struct
import sys

import google_crc32c

sys.path.insert(0, str(Path(__file__).resolve().parents[3] / "proto/eegdb/v1"))
import protocol_pb2 as pb

U32 = struct.Struct("<I")


def send(stream, envelope):
    body = envelope.SerializeToString()
    frame = b"EDB" + U32.pack(len(body)) + body
    stream.sendall(frame + U32.pack(google_crc32c.value(frame)))


def receive(reader):
    header = reader.read(7)
    if len(header) != 7 or header[:3] != b"EDB":
        raise ValueError("invalid frame header")
    size = U32.unpack(header[3:])[0]
    if not 1 <= size <= 64 * 1024 * 1024:
        raise ValueError("invalid frame length")
    body = reader.read(size)
    if len(body) != size or reader.read(4) != U32.pack(google_crc32c.value(header + body)):
        raise ValueError("truncated frame or CRC32C mismatch")
    return pb.Envelope.FromString(body)


def demo(stream, reader, args, password):
    request_id = 0

    def call(field, request):
        nonlocal request_id
        request_id += 1
        send(stream, pb.Envelope(protocol_version=1, database_id=args.database,
                                 request_id=request_id, **{field: request}))
        reply = receive(reader)
        if reply.protocol_version != 1 or reply.request_id != request_id:
            raise ValueError("unexpected reply header")
        if reply.HasField("error_response"):
            raise RuntimeError(reply.error_response)
        expected = field.removesuffix("_request") + "_response"
        if reply.WhichOneof("body") != expected:
            raise ValueError(f"expected {expected}")
        return getattr(reply, expected)

    hello = call("handshake_request", pb.HandshakeRequest(client_name="python-quickstart"))
    if hello.auth_required:
        auth = call("auth_request", pb.AuthRequest(username=args.user, password=password))
        if not auth.authenticated:
            raise RuntimeError("authentication failed")

    channel = pb.ChannelDefinition(channel_id=0, label="F3", type="EEG", unit="uV",
                                   sample_rate=256, data_type=pb.DATA_TYPE_INT16,
                                   digital_min=-32768, digital_max=32767,
                                   physical_min=-500, physical_max=500)
    study = call("create_study_request", pb.CreateStudyRequest(name="tcp-demo", channels=[channel]))
    sid = study.study.study_id
    if not sid:
        raise ValueError("missing study ID")
    print("study_id:", sid)
    data = struct.pack("<4h", 12, 0, -8, 9)
    written = call("write_batch_request", pb.WriteBatchRequest(
        study_id=sid, channel_id=0, data_type=pb.DATA_TYPE_INT16,
        start_index=0, sample_count=4, samples_le=data))
    if written.written != 4:
        raise ValueError("write count mismatch")
    result = call("query_channel_request", pb.QueryChannelRequest(
        study_id=sid, channel_id=0, start_index=0, end_index=4))
    spans = [(s.start_index, s.sample_count) for s in result.spans]
    if (result.data_type != pb.DATA_TYPE_INT16 or result.sample_count != 4
            or result.samples_le != data or spans != [(0, 4)]):
        raise ValueError("readback mismatch")
    print("verified:", list(struct.unpack("<4h", result.samples_le)))
    send(stream, pb.Envelope(protocol_version=1, database_id=args.database,
                             request_id=request_id + 1, close_request=pb.CloseRequest()))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--host", default="localhost")
    parser.add_argument("--port", type=int, default=8081)
    parser.add_argument("--ca", default="data/tls/ca.crt")
    parser.add_argument("--database", default="default")
    parser.add_argument("--user", required=True)
    args = parser.parse_args()
    password = getpass.getpass() if sys.stdin.isatty() else sys.stdin.readline().rstrip("\r\n")
    context = ssl.create_default_context(cafile=args.ca)
    with socket.create_connection((args.host, args.port), timeout=10) as sock:
        with context.wrap_socket(sock, server_hostname=args.host) as stream:
            with stream.makefile("rb") as reader:
                demo(stream, reader, args, password)
