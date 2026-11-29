package main

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Vitaliy-Pikalo/compute-job-ledger/internal/risk"
)

var errResultRejected = errors.New("result rejected for this attempt")

type execution struct {
	JobID     int64       `json:"job_id"`
	AttemptID int64       `json:"attempt_id"`
	Result    risk.Result `json:"result"`
}

func executeOne(ctx context.Context, db *sql.DB) (any, error) {
	var run execution
	var seed int64
	var trials int
	err := db.QueryRowContext(ctx, "SELECT attempt_id, job_id, seed, trials FROM public.start_attempt()").
		Scan(&run.AttemptID, &run.JobID, &seed, &trials)
	if err != nil {
		return nil, err
	}
	run.Result, err = risk.Run(seed, trials)
	if err != nil {
		return nil, err
	}
	var accepted bool
	err = db.QueryRowContext(ctx, "SELECT public.accept_result($1, $2)", run.AttemptID, run.Result.Losses).Scan(&accepted)
	if err != nil {
		return nil, err
	}
	if !accepted {
		return nil, errResultRejected
	}
	return run, nil
}
