# EEGDB TCP Protobuf v1

This protocol replaces every earlier EEGDB TCP wire format. It intentionally
does not provide a compatibility mode.

## Frame

```text
+----------+------------------+----------------+------------------+
| Magic    | Envelope length  | Envelope       | CRC32C           |
| "EDB" 3B | uint32 LE 4B     | N bytes        | uint32 LE 4B     |
+----------+------------------+----------------+------------------+
```

`Envelope length` counts only the serialized Protobuf `Envelope`. It must be
between 1 byte and 64 MiB. CRC32C uses the Castagnoli polynomial and covers the
exact received bytes:

```text
CRC32C(Magic || encoded_length || serialized_envelope)
```

The receiver must validate the length before allocating the envelope buffer
and must calculate CRC over the received bytes rather than a reserialized
message.

## Recovery after authentication

An authenticated connection is not closed because of a bad magic value,
invalid length, CRC mismatch, malformed Protobuf, or unsupported message.
Instead, the parser returns to a bounded `EDB` magic search and continues.
Request-level errors use the request ID when it was decoded; connection-level
parse errors use request ID zero.

Recovery is protected by bounded buffering, per-connection memory and
concurrency limits, error metrics, log rate limiting, and read throttling after
repeated invalid candidates.

Unauthenticated connections may still be closed after authentication failure
or timeout. Client disconnects, fatal socket errors, and server shutdown also
end a connection.

## Contract source

[`proto/eegdb/v1/protocol.proto`](../proto/eegdb/v1/protocol.proto) is the only
TCP API schema source. Go and Python code must be generated from it and must
not contain hand-written Protobuf wire encoders.
