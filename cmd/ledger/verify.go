package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/Vitaliy-Pikalo/compute-job-ledger/internal/audit"
)

func verify(args []string, out, diagnostics io.Writer) int {
	flags := flag.NewFlagSet("verify", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(diagnostics, "verify accepts no arguments")
		return 2
	}
	head, code := verifiedHead(diagnostics)
	if code != 0 {
		return code
	}
	if err := json.NewEncoder(out).Encode(head); err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	return 0
}

func verifiedHead(diagnostics io.Writer) (audit.Head, int) {
	db, code := openDatabase(diagnostics)
	if code != 0 {
		return audit.Head{}, code
	}
	defer db.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	head, err := audit.Verify(ctx, db)
	if errors.Is(err, audit.ErrInvalid) {
		fmt.Fprintln(diagnostics, err)
		return audit.Head{}, 3
	}
	if err != nil {
		fmt.Fprintln(diagnostics, "could not read audit history; check connection, permissions and migrations")
		return audit.Head{}, 1
	}
	return head, 0
}
