// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command runpool-helper is what Runpool puts beside a job: PID 1 of its
// capsule, and the gateway that is its only neighbour. It links nothing but
// the standard library.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/gateway"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/helper"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/order"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/witness"
)

const usage = "usage: runpool-helper capsule | gateway TOOLS | call"

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) //nolint:forbidigo // the first context of the program
}

func run(ctx context.Context, arguments []string, in io.Reader, out, log io.Writer) int {
	verb := ""
	if len(arguments) > 0 {
		verb = arguments[0]
	}
	var err error
	switch {
	case verb == "capsule" && len(arguments) == 1:
		return helper.Capsule{In: in, Words: out, Log: log}.Run(ctx)
	case verb == "gateway" && len(arguments) == 2:
		ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
		err = gateway.Run(ctx, arguments[1], in, out)
	case verb == "call" && len(arguments) == 1:
		err = call(ctx, in, out)
	default:
		err = fmt.Errorf("%s", usage)
	}
	if err != nil {
		_, _ = fmt.Fprintln(log, "runpool-helper:", err) // The code says it too.
		return 2
	}
	return 0
}

// maxCalls is how long the list of calls may be.
const maxCalls = 1 << 20

// call sends each number of a list to its address.
func call(ctx context.Context, in io.Reader, out io.Writer) error {
	text, err := io.ReadAll(io.LimitReader(in, maxCalls))
	if err != nil {
		return err
	}
	var tries []witness.Try
	if err := order.Strict(text, &tries); err != nil {
		return fmt.Errorf("the list of calls: %w", err)
	}
	return json.NewEncoder(out).Encode(map[string]int{"calls": len(tries), "sent": witness.Call(ctx, tries)})
}
