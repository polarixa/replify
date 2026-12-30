// Package locktoken generates the lock ownership tokens of the idempotency stores.
package locktoken

import (
	"crypto/rand"
	"encoding/hex"
)

// New returns a token of 32 hexadecimal characters read from [crypto/rand]. It is
// safe for concurrent use.
func New() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
