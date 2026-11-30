package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/Vitaliy-Pikalo/compute-job-ledger/internal/risk"
)

const crashExit = 86

type crashBeforeWrite struct{}

func (crashBeforeWrite) Write([]byte) (int, error) {
	os.Exit(crashExit)
	return 0, nil
}

func TestCrashBeforeAcknowledgement(t *testing.T) {
	if mode := os.Getenv("LEDGER_TEST_CHILD"); mode != "" {
		var out io.Writer = os.Stdout
		if mode == "crash" {
			out = crashBeforeWrite{}
		}
		os.Exit(run([]string{"work"}, out, os.Stderr))
	}

	adminURL := os.Getenv("LEDGER_CRASH_TEST_ADMIN_URL")
	if adminURL == "" {
		t.Skip("requires an idle, migrated test database")
	}
	workerURL := os.Getenv("LEDGER_DATABASE_URL")
	if workerURL == "" {
		t.Fatal("set LEDGER_DATABASE_URL to the test worker login")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := sql.Open("postgres", adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	var jobID int64
	err = admin.QueryRowContext(ctx, `INSERT INTO public.jobs(request_id,input_hash,seed,trials)
        VALUES (gen_random_uuid()::text,decode(repeat('ab',32),'hex'),42,1000) RETURNING id`).Scan(&jobID)
	if err != nil {
		t.Fatal(err)
	}

	workerProcess := func(mode string, wantExit int, wantOutput string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCrashBeforeAcknowledgement$")
		cmd.Env = append(os.Environ(), "LEDGER_TEST_CHILD="+mode)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		if cmd.ProcessState.ExitCode() != wantExit || stdout.String() != wantOutput {
			t.Fatalf("%s: exit %d, stdout %q, stderr %q", mode, cmd.ProcessState.ExitCode(), stdout.String(), stderr.String())
		}
	}
	workerProcess("crash", crashExit, "")

	type receipt struct {
		attemptID  int64
		losses     int
		acceptedAt time.Time
		attempts   int
	}
	readReceipt := func() receipt {
		t.Helper()
		var r receipt
		err := admin.QueryRowContext(ctx, `SELECT accepted_attempt_id, losses, accepted_at,
            (SELECT count(*) FROM public.job_attempts WHERE job_id=j.id)
            FROM public.jobs j WHERE j.id=$1`, jobID).Scan(&r.attemptID, &r.losses, &r.acceptedAt, &r.attempts)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	before := readReceipt()
	expected, err := risk.Run(42, 1000)
	if err != nil || before.losses != expected.Losses || before.attempts != 1 {
		t.Fatalf("unexpected receipt after worker exit: %+v", before)
	}

	workerProcess("restart", 0, "null\n")
	worker, err := sql.Open("postgres", workerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Close()
	var acknowledged bool
	err = worker.QueryRowContext(ctx, "SELECT public.accept_result($1,$2)", before.attemptID, before.losses).Scan(&acknowledged)
	if err != nil || !acknowledged {
		t.Fatalf("completion replay: accepted=%t, error=%v", acknowledged, err)
	}
	if after := readReceipt(); after != before {
		t.Fatalf("receipt changed across restart and replay: before=%+v after=%+v", before, after)
	}
}
