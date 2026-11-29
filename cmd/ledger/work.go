package main

import (
	"context"
	"database/sql"

	"github.com/Vitaliy-Pikalo/compute-job-ledger/internal/risk"
)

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
	return run, err
}
