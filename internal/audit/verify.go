package audit

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
)

type Head struct {
	Sequence int64  `json:"sequence"`
	Hash     string `json:"hash"`
}

// Verify reads the events and stored head in one read-only snapshot.
func Verify(ctx context.Context, db *sql.DB) (Head, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return Head{}, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT seq, recorded_us, actor, relation_name, operation,
		before_row, after_row, previous_hash, event_hash FROM public.audit_events ORDER BY seq`)
	if err != nil {
		return Head{}, err
	}
	defer rows.Close()
	var c chain
	for rows.Next() {
		var e event
		if err := rows.Scan(&e.seq, &e.micros, &e.actor, &e.table, &e.op, &e.before, &e.after, &e.previousHash, &e.selfHash); err != nil {
			return Head{}, err
		}
		if err := c.append(e); err != nil {
			return Head{}, err
		}
	}
	if err := rows.Err(); err != nil {
		return Head{}, err
	}

	var seq int64
	var hash []byte
	err = tx.QueryRowContext(ctx, "SELECT seq, hash FROM public.audit_head WHERE singleton").Scan(&seq, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return Head{}, fmt.Errorf("%w: missing head", ErrInvalid)
	}
	if err != nil {
		return Head{}, err
	}
	if c.seq != seq || !bytes.Equal(c.hash[:], hash) {
		return Head{}, fmt.Errorf("%w: stored head differs from verified sequence %d", ErrInvalid, c.seq)
	}
	if err := tx.Commit(); err != nil {
		return Head{}, err
	}
	return Head{Sequence: seq, Hash: hex.EncodeToString(c.hash[:])}, nil
}
