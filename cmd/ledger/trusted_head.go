package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"

	"github.com/Vitaliy-Pikalo/compute-job-ledger/internal/audit"
	"github.com/Vitaliy-Pikalo/compute-job-ledger/internal/checkpoint"
)

func readTrustedHead(file, keyFile string) (audit.Head, error) {
	keyData, err := os.ReadFile(keyFile)
	if err != nil {
		return audit.Head{}, err
	}
	block, rest := pem.Decode(keyData)
	if block == nil || block.Type != "PUBLIC KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return audit.Head{}, errors.New("expected one public key in PEM format")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	pub, ok := parsed.(ed25519.PublicKey)
	if err != nil || !ok {
		return audit.Head{}, errors.New("expected an Ed25519 public key")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return audit.Head{}, err
	}
	var signed checkpoint.Signed
	// An absent sequence must not silently become a valid genesis sequence.
	signed.Sequence = -1
	if err := json.Unmarshal(data, &signed); err != nil {
		return audit.Head{}, fmt.Errorf("%w: malformed checkpoint JSON", audit.ErrInvalid)
	}
	if err := signed.Authenticate(pub); err != nil {
		return audit.Head{}, fmt.Errorf("%w: %v", audit.ErrInvalid, err)
	}
	return signed.Head, nil
}
