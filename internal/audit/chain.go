// Package audit verifies the ledger's version 1 audit history.
package audit

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

var ErrInvalid = errors.New("invalid audit history")

type event struct {
	seq, micros            int64
	actor, table, op       string
	before, after          *string
	previousHash, selfHash []byte
}

type chain struct {
	seq  int64
	hash [sha256.Size]byte
}

func (c *chain) append(e event) error {
	if e.seq != c.seq+1 {
		return fmt.Errorf("%w: expected sequence %d, found %d", ErrInvalid, c.seq+1, e.seq)
	}
	if !bytes.Equal(e.previousHash, c.hash[:]) {
		return fmt.Errorf("%w: previous hash at sequence %d", ErrInvalid, e.seq)
	}

	h := sha256.New()
	h.Write([]byte("compute-job-ledger/audit/v1"))
	h.Write(c.hash[:])
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(e.seq)))
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(e.micros)))
	for _, field := range []*string{&e.actor, &e.table, &e.op, e.before, e.after} {
		if field == nil {
			h.Write([]byte{0xff, 0xff, 0xff, 0xff})
			continue
		}
		h.Write(binary.BigEndian.AppendUint32(nil, uint32(len(*field))))
		h.Write([]byte(*field))
	}
	digest := h.Sum(nil)
	if !bytes.Equal(e.selfHash, digest) {
		return fmt.Errorf("%w: event hash at sequence %d", ErrInvalid, e.seq)
	}
	c.seq = e.seq
	copy(c.hash[:], digest)
	return nil
}
