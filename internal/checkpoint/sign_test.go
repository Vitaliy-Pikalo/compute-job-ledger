package checkpoint

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/Vitaliy-Pikalo/compute-job-ledger/internal/audit"
)

func TestSign(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	head := audit.Head{Sequence: 258, Hash: strings.Repeat("ab", 32)}
	signed, err := Sign(head, key)
	if err != nil || signed.Head != head || signed.Version != 1 {
		t.Fatalf("invalid signed head: %v", err)
	}
	suffix, err := hex.DecodeString("0000000000000102" + head.Hash)
	if err != nil {
		t.Fatal(err)
	}
	message := append([]byte("compute-job-ledger/checkpoint/v1\x00"), suffix...)
	if !ed25519.Verify(pub, message, signed.Signature) {
		t.Fatal("signature did not cover the version, sequence and raw hash")
	}
	message[len(message)-1] ^= 1
	if ed25519.Verify(pub, message, signed.Signature) {
		t.Fatal("altered hash passed verification")
	}
	if _, err := Sign(head, nil); err == nil {
		t.Fatal("missing key accepted")
	}
	for _, bad := range []audit.Head{{Sequence: -1, Hash: head.Hash}, {Hash: "ab"}, {Hash: strings.Repeat("AB", 32)}} {
		if _, err := Sign(bad, key); err == nil {
			t.Fatalf("invalid head accepted: %+v", bad)
		}
	}
}

func TestAuthenticate(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := Sign(audit.Head{Sequence: 1, Hash: strings.Repeat("ab", 32)}, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := signed.Authenticate(pub); err != nil {
		t.Fatal(err)
	}
	for _, alter := range []func(*Signed){
		func(s *Signed) { s.Version++ },
		func(s *Signed) { s.Sequence++ },
		func(s *Signed) { s.Hash = strings.Repeat("cd", 32) },
		func(s *Signed) { s.Signature = nil },
	} {
		changed := signed
		alter(&changed)
		if changed.Authenticate(pub) == nil {
			t.Fatal("accepted altered checkpoint")
		}
	}
	if signed.Authenticate(make(ed25519.PublicKey, ed25519.PublicKeySize)) == nil || signed.Authenticate(nil) == nil {
		t.Fatal("accepted incorrect verification key")
	}
}
