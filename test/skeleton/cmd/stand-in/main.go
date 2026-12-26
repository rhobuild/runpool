// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command stand-in takes the place of GitHub's runner in the skeleton: it
// gets its orders from the credential of one run and does the fixed steps.
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
)

const usage = "usage: stand-in run | work | fetch ADDRESS SHA256 | gateway-rules FOLDER"

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) //nolint:forbidigo // the first context of the program
}

func run(ctx context.Context, arguments []string, in io.Reader, out, log io.Writer) int {
	verb := ""
	if len(arguments) > 0 {
		verb = arguments[0]
	}
	code := 0
	var err error
	switch {
	case verb == "run" && len(arguments) == 1:
		code, err = job.Run(ctx, log)
	case verb == "work" && len(arguments) == 1:
		code, err = job.Work(ctx, in, log)
	case verb == "fetch" && len(arguments) == 3:
		_, err = job.Fetch(ctx, http.DefaultClient, log, arguments[1], arguments[2])
	case verb == "gateway-rules" && len(arguments) == 2:
		err = job.GatewayRules(ctx, arguments[1], out)
	default:
		code, err = 2, fmt.Errorf("%s", usage)
	}
	if err != nil {
		_, _ = fmt.Fprintln(log, "stand-in:", err) // The code says it too.
		return max(code, 1)
	}
	return code
}
