package tcpapi

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"

	protocolv1 "github.com/eegdb/eegdb/internal/gen/eegdb/v1"
	"google.golang.org/protobuf/proto"
)

const (
	ProtobufProtocolVersion = uint32(1)
	ProtobufMaxEnvelopeSize = uint32(64 << 20)
)

var (
	protobufFrameMagic = [3]byte{'E', 'D', 'B'}
	crc32cTable        = crc32.MakeTable(crc32.Castagnoli)
)

// RecoverableFrameError reports a malformed frame candidate. The reader
// remains usable and resumes its EDB magic search on the next call.
type RecoverableFrameError struct {
	Err error
}

func (e *RecoverableFrameError) Error() string {
	return "recoverable protobuf frame error: " + e.Err.Error()
}

func (e *RecoverableFrameError) Unwrap() error {
	return e.Err
}

// IsRecoverableFrameError reports whether parsing can continue on the same
// authenticated connection.
func IsRecoverableFrameError(err error) bool {
	var target *RecoverableFrameError
	return errors.As(err, &target)
}

// ProtobufFrameReader retains stream parsing state so a malformed candidate
// does not require closing an authenticated TCP connection.
type ProtobufFrameReader struct {
	reader     *bufio.Reader
	magicReady bool
}

func NewProtobufFrameReader(r io.Reader) *ProtobufFrameReader {
	if buffered, ok := r.(*bufio.Reader); ok {
		return &ProtobufFrameReader{reader: buffered}
	}
	return &ProtobufFrameReader{reader: bufio.NewReader(r)}
}

func (r *ProtobufFrameReader) ReadEnvelope() (*protocolv1.Envelope, error) {
	if !r.magicReady {
		discarded, err := r.searchMagic()
		if err != nil {
			return nil, err
		}
		r.magicReady = true
		if discarded > 0 {
			return nil, recoverableFrameErrorf("discarded %d byte(s) before EDB magic", discarded)
		}
	}
	r.magicReady = false

	var encodedLength [4]byte
	if _, err := io.ReadFull(r.reader, encodedLength[:]); err != nil {
		return nil, normalizeFrameReadError("read envelope length", err)
	}
	envelopeLength := binary.LittleEndian.Uint32(encodedLength[:])
	if envelopeLength == 0 || envelopeLength > ProtobufMaxEnvelopeSize {
		return nil, recoverableFrameErrorf("invalid envelope length %d", envelopeLength)
	}

	envelopeBytes := make([]byte, envelopeLength)
	if _, err := io.ReadFull(r.reader, envelopeBytes); err != nil {
		return nil, normalizeFrameReadError("read envelope", err)
	}
	var encodedCRC [4]byte
	if _, err := io.ReadFull(r.reader, encodedCRC[:]); err != nil {
		return nil, normalizeFrameReadError("read crc32c", err)
	}

	checksumInput := make([]byte, 0, len(protobufFrameMagic)+len(encodedLength)+len(envelopeBytes))
	checksumInput = append(checksumInput, protobufFrameMagic[:]...)
	checksumInput = append(checksumInput, encodedLength[:]...)
	checksumInput = append(checksumInput, envelopeBytes...)
	gotCRC := crc32.Checksum(checksumInput, crc32cTable)
	wantCRC := binary.LittleEndian.Uint32(encodedCRC[:])
	if gotCRC != wantCRC {
		return nil, recoverableFrameErrorf("crc32c mismatch: got %08x want %08x", gotCRC, wantCRC)
	}

	envelope := new(protocolv1.Envelope)
	if err := proto.Unmarshal(envelopeBytes, envelope); err != nil {
		return nil, &RecoverableFrameError{Err: fmt.Errorf("decode envelope: %w", err)}
	}
	if envelope.GetProtocolVersion() != ProtobufProtocolVersion {
		return nil, recoverableFrameErrorf("unsupported protocol version %d", envelope.GetProtocolVersion())
	}
	if envelope.GetBody() == nil {
		return nil, recoverableFrameErrorf("envelope body is required")
	}
	return envelope, nil
}

func (r *ProtobufFrameReader) searchMagic() (int, error) {
	matched := 0
	discarded := 0
	for {
		value, err := r.reader.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return 0, io.EOF
			}
			return 0, fmt.Errorf("search EDB magic: %w", err)
		}
		if value == protobufFrameMagic[matched] {
			matched++
			if matched == len(protobufFrameMagic) {
				return discarded, nil
			}
			continue
		}
		discarded += matched + 1
		if value == protobufFrameMagic[0] {
			matched = 1
			discarded--
		} else {
			matched = 0
		}
	}
}

func WriteProtobufEnvelope(w io.Writer, envelope *protocolv1.Envelope) error {
	if envelope == nil || envelope.GetBody() == nil {
		return fmt.Errorf("envelope body is required")
	}
	if envelope.ProtocolVersion == 0 {
		envelope.ProtocolVersion = ProtobufProtocolVersion
	}
	if envelope.GetProtocolVersion() != ProtobufProtocolVersion {
		return fmt.Errorf("unsupported protocol version %d", envelope.GetProtocolVersion())
	}
	envelopeBytes, err := (proto.MarshalOptions{Deterministic: true}).Marshal(envelope)
	if err != nil {
		return fmt.Errorf("encode envelope: %w", err)
	}
	if len(envelopeBytes) == 0 || uint64(len(envelopeBytes)) > uint64(ProtobufMaxEnvelopeSize) {
		return fmt.Errorf("invalid envelope length %d", len(envelopeBytes))
	}

	frame := make([]byte, 3+4+len(envelopeBytes)+4)
	copy(frame[:3], protobufFrameMagic[:])
	binary.LittleEndian.PutUint32(frame[3:7], uint32(len(envelopeBytes)))
	copy(frame[7:], envelopeBytes)
	checksumEnd := 7 + len(envelopeBytes)
	binary.LittleEndian.PutUint32(frame[checksumEnd:], crc32.Checksum(frame[:checksumEnd], crc32cTable))
	return writeFull(w, frame)
}

func writeFull(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return fmt.Errorf("write protobuf frame: %w", err)
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

func recoverableFrameErrorf(format string, args ...any) error {
	return &RecoverableFrameError{Err: fmt.Errorf(format, args...)}
}

func normalizeFrameReadError(operation string, err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return io.EOF
	}
	return fmt.Errorf("%s: %w", operation, err)
}
