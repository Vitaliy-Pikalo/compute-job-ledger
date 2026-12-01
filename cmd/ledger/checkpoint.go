package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Vitaliy-Pikalo/compute-job-ledger/internal/checkpoint"
)

func checkpointCommand(args []string, out, diagnostics io.Writer) int {
	flags := flag.NewFlagSet("checkpoint", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	keyPath := flags.String("key", "", "path to an Ed25519 PKCS#8 PEM private key")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *keyPath == "" || flags.NArg() != 0 {
		fmt.Fprintln(diagnostics, "usage: ledger checkpoint -key PATH")
		return 2
	}
	data, err := os.ReadFile(*keyPath)
	if err != nil {
		fmt.Fprintln(diagnostics, "could not read checkpoint signing key")
		return 1
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "PRIVATE KEY" || len(bytes.TrimSpace(rest)) != 0 {
		fmt.Fprintln(diagnostics, "expected one PKCS#8 private key in PEM format")
		return 1
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := parsed.(ed25519.PrivateKey)
	if err != nil || !ok {
		fmt.Fprintln(diagnostics, "expected an Ed25519 private key")
		return 1
	}
	head, code := verifiedHead(diagnostics, nil)
	if code != 0 {
		return code
	}
	signed, err := checkpoint.Sign(head, key)
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	if err := json.NewEncoder(out).Encode(signed); err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	return 0
}
