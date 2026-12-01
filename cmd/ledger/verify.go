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
	file := flags.String("checkpoint", "", "retained signed checkpoint JSON")
	key := flags.String("public-key", "", "trusted Ed25519 public key PEM")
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
	var anchor *audit.Head
	if flags.NFlag() > 0 {
		if *file == "" || *key == "" {
			fmt.Fprintln(diagnostics, "provide both -checkpoint and -public-key")
			return 2
		}
		trusted, err := readTrustedHead(*file, *key)
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			if errors.Is(err, audit.ErrInvalid) {
				return 3
			}
			return 1
		}
		anchor = &trusted
	}
	head, code := verifiedHead(diagnostics, anchor)
	if code != 0 {
		return code
	}
	if err := json.NewEncoder(out).Encode(head); err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	return 0
}

func verifiedHead(diagnostics io.Writer, anchor *audit.Head) (audit.Head, int) {
	db, code := openDatabase(diagnostics)
	if code != 0 {
		return audit.Head{}, code
	}
	defer db.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	head, err := audit.VerifyFrom(ctx, db, anchor)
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
