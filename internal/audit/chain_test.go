package audit

import (
	"encoding/hex"
	"errors"
	"testing"
)

func TestWriterVector(t *testing.T) {
	after := "é\n|"
	digest, err := hex.DecodeString("65ab5e345aaccedc102c9d7c768bceebb9bc7b6466c578e0237fe9f4511b53b2")
	if err != nil {
		t.Fatal(err)
	}
	first := event{1, 42, "worker", "jobs", "UPDATE", nil, &after, make([]byte, 32), digest}
	var c chain
	if err := c.append(first); err != nil {
		t.Fatal(err)
	}
	if c.seq != 1 || hex.EncodeToString(c.hash[:]) != hex.EncodeToString(digest) {
		t.Fatal("verified head differs from writer vector")
	}
	if err := c.append(first); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate sequence: %v", err)
	}

	empty := ""
	for _, alter := range []func(*event){
		func(e *event) { e.seq++ },
		func(e *event) { e.previousHash = digest },
		func(e *event) { e.before = &empty },
		func(e *event) { e.selfHash = nil },
	} {
		e := first
		alter(&e)
		var fresh chain
		if err := fresh.append(e); !errors.Is(err, ErrInvalid) || fresh != (chain{}) {
			t.Fatalf("invalid event advanced chain or gave wrong error: %v", err)
		}
	}
}
