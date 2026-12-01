// Package checkpoint signs verified ledger heads for storage outside the database.
package checkpoint

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/Vitaliy-Pikalo/compute-job-ledger/internal/audit"
)

type Signed struct {
	Version int `json:"version"`
	audit.Head
	Signature []byte `json:"signature"`
}

func Sign(head audit.Head, key ed25519.PrivateKey) (Signed, error) {
	hash, err := hex.DecodeString(head.Hash)
	if err != nil || len(hash) != sha256.Size || head.Hash != strings.ToLower(head.Hash) || head.Sequence < 0 {
		return Signed{}, errors.New("invalid checkpoint head")
	}
	if len(key) != ed25519.PrivateKeySize {
		return Signed{}, errors.New("invalid Ed25519 signing key")
	}
	message := []byte("compute-job-ledger/checkpoint/v1\x00")
	message = binary.BigEndian.AppendUint64(message, uint64(head.Sequence))
	message = append(message, hash...)
	return Signed{Version: 1, Head: head, Signature: ed25519.Sign(key, message)}, nil
}
