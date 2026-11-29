package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/lib/pq"
)

type lease struct {
	JobID     int64     `json:"job_id"`
	Seed      int64     `json:"seed"`
	Trials    int       `json:"trials"`
	Token     string    `json:"lease_token"`
	ExpiresAt time.Time `json:"expires_at"`
}

func claimOne(ctx context.Context, db *sql.DB) (any, error) {
	var result lease
	err := db.QueryRowContext(ctx, "SELECT job_id, seed, trials, token, expires_at FROM public.claim_job()").
		Scan(&result.JobID, &result.Seed, &result.Trials, &result.Token, &result.ExpiresAt)
	return result, err
}

func workerCommand(name string, poll func(context.Context, *sql.DB) (any, error), args []string, out, diagnostics io.Writer) int {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(diagnostics, name, "accepts no arguments")
		return 2
	}
	db, code := openDatabase(diagnostics)
	if code != 0 {
		return code
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	response, err := poll(ctx, db)
	var pgError *pq.Error
	switch {
	case err == nil:
	case errors.Is(err, errResultRejected):
		fmt.Fprintln(diagnostics, err)
		return 3
	case errors.Is(err, sql.ErrNoRows):
		response = nil
	case errors.As(err, &pgError) && pgError.Code == "42501":
		fmt.Fprintln(diagnostics, name, "permission denied")
		return 4
	default:
		fmt.Fprintln(diagnostics, name, "failed; check connectivity, credentials and migrations")
		return 1
	}
	if err := json.NewEncoder(out).Encode(response); err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	return 0
}
