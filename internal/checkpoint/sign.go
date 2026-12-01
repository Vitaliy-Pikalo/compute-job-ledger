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
	message, err := messageV1(head)
	if err != nil {
		return Signed{}, err
	}
	if len(key) != ed25519.PrivateKeySize {
		return Signed{}, errors.New("invalid Ed25519 signing key")
	}
	return Signed{Version: 1, Head: head, Signature: ed25519.Sign(key, message)}, nil
}

func (s Signed) Authenticate(key ed25519.PublicKey) error {
	if s.Version != 1 {
		return errors.New("unsupported checkpoint version")
	}
	message, err := messageV1(s.Head)
	if err != nil {
		return err
	}
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, message, s.Signature) {
		return errors.New("invalid checkpoint signature")
	}
	return nil
}

func messageV1(head audit.Head) ([]byte, error) {
	hash, err := hex.DecodeString(head.Hash)
	if err != nil || len(hash) != sha256.Size || head.Hash != strings.ToLower(head.Hash) || head.Sequence < 0 {
		return nil, errors.New("invalid checkpoint head")
	}
	message := []byte("compute-job-ledger/checkpoint/v1\x00")
	message = binary.BigEndian.AppendUint64(message, uint64(head.Sequence))
	message = append(message, hash...)
	return message, nil
}
