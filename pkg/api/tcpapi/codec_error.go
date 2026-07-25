package tcpapi

import (
	"encoding/binary"
	"fmt"
)

func EncodeError(code uint8, msg string) []byte {
	msgBytes := []byte(msg)
	buf := make([]byte, 1+2+len(msgBytes))
	buf[0] = code
	binary.LittleEndian.PutUint16(buf[1:], uint16(len(msgBytes)))
	copy(buf[3:], msgBytes)
	return buf
}

// DecodeError decodes an error message.
func DecodeError(data []byte) (code uint8, msg string, err error) {
	if len(data) < 3 {
		return 0, "", fmt.Errorf("error msg too short")
	}
	code = data[0]
	msgLen := int(binary.LittleEndian.Uint16(data[1:3]))
	if len(data) < 3+msgLen {
		return 0, "", fmt.Errorf("error msg truncated")
	}
	return code, string(data[3 : 3+msgLen]), nil
}

// EncodeCreateStudy encodes a create-study request.
// attrsJSON may be nil or empty; it is a JSON object matching common.StudyAttrs.
