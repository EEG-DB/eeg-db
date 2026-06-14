package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

const (
	NonceSize = 32
	ProofSize = 32
	nonceTTL  = 60 * time.Second
)

// ComputeProof derives the auth proof: SHA256(tokenHash || nonce).
func ComputeProof(tokenHash []byte, nonce []byte) [ProofSize]byte {
	h := sha256.New()
	h.Write(tokenHash)
	h.Write(nonce)
	var out [ProofSize]byte
	copy(out[:], h.Sum(nil))
	return out
}

// ClientProof computes proof from plaintext token and server nonce.
func ClientProof(plaintextToken string, nonce []byte) [ProofSize]byte {
	return ComputeProof(tokenHashBytes(plaintextToken), nonce)
}

// NewSessionNonce generates a fresh random nonce (TCP handshake).
func NewSessionNonce() ([]byte, error) {
	b := make([]byte, NonceSize)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

func proofEqual(a, b []byte) bool {
	if len(a) != ProofSize || len(b) != ProofSize {
		return false
	}
	return subtle.ConstantTimeCompare(a, b) == 1
}

type nonceCache struct {
	mu    sync.Mutex
	items map[string]time.Time
}

func newNonceCache() *nonceCache {
	return &nonceCache{items: make(map[string]time.Time)}
}

func (c *nonceCache) issue() ([]byte, error) {
	b := make([]byte, NonceSize)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	key := hex.EncodeToString(b)
	exp := time.Now().UTC().Add(nonceTTL)
	c.mu.Lock()
	c.items[key] = exp
	c.cleanupLocked()
	c.mu.Unlock()
	return b, nil
}

func (c *nonceCache) consume(nonce []byte) error {
	if len(nonce) != NonceSize {
		return fmt.Errorf("invalid nonce length")
	}
	key := hex.EncodeToString(nonce)
	now := time.Now().UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	exp, ok := c.items[key]
	if !ok || now.After(exp) {
		return fmt.Errorf("nonce expired or unknown")
	}
	delete(c.items, key)
	return nil
}

func (c *nonceCache) cleanupLocked() {
	now := time.Now().UTC()
	for k, exp := range c.items {
		if now.After(exp) {
			delete(c.items, k)
		}
	}
}

func tokenHashBytes(plaintext string) []byte {
	sum := sha256.Sum256([]byte(plaintext))
	return sum[:]
}
