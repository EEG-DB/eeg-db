package tcpapi

import "fmt"

func EncodeHandshakeReq(clientName string) []byte {
	nameBytes := []byte(clientName)
	buf := make([]byte, 1+1+len(nameBytes))
	buf[0] = ProtocolVersion
	buf[1] = uint8(len(nameBytes))
	copy(buf[2:], nameBytes)
	return buf
}

// DecodeHandshakeReq decodes a handshake request.
func DecodeHandshakeReq(data []byte) (version uint8, clientName string, err error) {
	if len(data) < 2 {
		return 0, "", fmt.Errorf("handshake req too short")
	}
	version = data[0]
	nameLen := int(data[1])
	if len(data) < 2+nameLen {
		return 0, "", fmt.Errorf("handshake req name truncated")
	}
	return version, string(data[2 : 2+nameLen]), nil
}

// EncodeHandshakeResp encodes a handshake response with optional auth nonce.
func EncodeHandshakeResp(status uint8, serverVersion string, nonce []byte) []byte {
	verBytes := []byte(serverVersion)
	buf := make([]byte, 1+1+len(verBytes)+1+len(nonce))
	buf[0] = status
	buf[1] = uint8(len(verBytes))
	copy(buf[2:], verBytes)
	off := 2 + len(verBytes)
	buf[off] = uint8(len(nonce))
	copy(buf[off+1:], nonce)
	return buf
}

// DecodeHandshakeResp decodes a handshake response.
func DecodeHandshakeResp(data []byte) (status uint8, serverVersion string, nonce []byte, err error) {
	if len(data) < 2 {
		return 0, "", nil, fmt.Errorf("handshake resp too short")
	}
	status = data[0]
	verLen := int(data[1])
	if len(data) < 2+verLen {
		return 0, "", nil, fmt.Errorf("handshake resp version truncated")
	}
	serverVersion = string(data[2 : 2+verLen])
	rest := data[2+verLen:]
	if len(rest) == 0 {
		return status, serverVersion, nil, nil
	}
	nonceLen := int(rest[0])
	if len(rest) < 1+nonceLen {
		return 0, "", nil, fmt.Errorf("handshake resp nonce truncated")
	}
	if nonceLen > 0 {
		nonce = append([]byte(nil), rest[1:1+nonceLen]...)
	}
	return status, serverVersion, nonce, nil
}

const authProofSize = 32

// EncodeAuthProof encodes token name + proof (SHA256, 32 bytes).
func EncodeAuthProof(tokenName string, proof []byte) ([]byte, error) {
	if len(proof) != authProofSize {
		return nil, fmt.Errorf("proof must be %d bytes", authProofSize)
	}
	name := []byte(tokenName)
	buf := make([]byte, 1+len(name)+authProofSize)
	buf[0] = uint8(len(name))
	copy(buf[1:], name)
	copy(buf[1+len(name):], proof)
	return buf, nil
}

// DecodeAuthProof decodes token name + proof.
func DecodeAuthProof(data []byte) (tokenName string, proof []byte, err error) {
	if len(data) < 1+authProofSize {
		return "", nil, fmt.Errorf("auth proof too short")
	}
	nameLen := int(data[0])
	if len(data) < 1+nameLen+authProofSize {
		return "", nil, fmt.Errorf("auth proof name truncated")
	}
	tokenName = string(data[1 : 1+nameLen])
	proof = append([]byte(nil), data[1+nameLen:1+nameLen+authProofSize]...)
	return tokenName, proof, nil
}

// EncodeAuthResp encodes auth proof result.
func EncodeAuthResp(status uint8) []byte {
	return []byte{status}
}

// DecodeAuthResp decodes auth proof result (0=ok).
func DecodeAuthResp(data []byte) (status uint8, err error) {
	if len(data) < 1 {
		return 0, fmt.Errorf("auth resp too short")
	}
	return data[0], nil
}

// EncodeWriteSample encodes a single sample write.
