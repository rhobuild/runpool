// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command check judges this tree, the same on a computer and on GitHub.
//
//	go tool check                       lint, build and test
//	go tool check lint                  one group
//	go tool check code sql              some checks, by name
//	go tool check test -run X ./internal/runners
//	go tool check capsules -cell NAME   the image of version 2 at its work, on that machine
//	go tool check docker -cell NAME     what else needs an engine, on that machine
//
// With -controller, -capsule and -version the last one judges the two images of a
// release, which a registry has, and not what this tree builds.
//
// The checks of a call start together and none stops another. Each failure is
// told once, with its file and line, and on GitHub it is an annotation too.
//
// It ends with 0 when the tree holds, with 1 when it does not, with 2 when it
// could not judge, and with 3 when it judged nothing or only a part. go run
// turns each of them into 1, and go tool keeps them.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/rhobuild/runpool/v2/tools/cell"
)

// callLimit is how long a call may take. It ends what hangs and measures no speed,
// so it leaves room for the slowest machine. It is under the limit of the job that
// makes it, so that what hung is named here and not lost with the machine.
const callLimit = 12 * time.Minute

func main() {
	// A terminal that closes tells this command alone, since each program of a
	// check has a group of its own.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP) //nolint:forbidigo // the first context of the program
	code := run(ctx, os.Args[1:], os.Stdout)
	stop()
	os.Exit(int(code))
}

func run(ctx context.Context, args []string, out io.Writer) code {
	ask, err := read(args)
	if err != nil {
		_, _ = fmt.Fprintf(out, "%s\n%v\n", usage(), err)
		return stopped
	}
	if ask.help {
		_, _ = fmt.Fprint(out, usage())
		return partial // it judged nothing
	}
	limit := ask.limit()
	ctx, cancel := context.WithTimeoutCause(ctx, limit, fmt.Errorf("the limit of %s ended", limit))
	defer cancel()
	r := newReport(out, os.Getenv("GITHUB_ACTIONS") == "true", limit)
	t, err := openTree(ctx)
	if err != nil {
		r.add("tree", verdict{err: err}, 0)
		return r.close()
	}
	t.tells = r.tell
	start := time.Now()
	if v := t.download(ctx, ask.modules()); v.code() != holds {
		r.add("download", v, time.Since(start))
		return r.close()
	}
	var all sync.WaitGroup
	for _, c := range ask.checks {
		all.Go(func() {
			start := time.Now()
			r.add(c.name, c.judge(ctx, t, ask), time.Since(start))
		})
	}
	all.Wait()
	return r.close()
}

// asked is what one call wants judged.
type asked struct {
	help     bool
	checks   []check
	pattern  string       // of the tests to run; empty for all
	packages []string     // to test; empty for all
	machine  cell.Cell    // that the suites of an engine run on
	release  cell.Release // whose images they judge; empty for those of this tree
}

// limit is how long the call may take: what the check that needs the most does,
// since they run together.
func (a asked) limit() (longest time.Duration) {
	for _, c := range a.checks {
		longest = max(longest, c.limit)
	}
	return longest
}

// modules are the folders of the modules that the call reads: that of the
// product, and those of the programs that its checks run.
func (a asked) modules() []string {
	found := []string{"."}
	for _, c := range a.checks {
		found = append(found, c.tools...)
	}
	slices.Sort(found)
	return slices.Compact(found)
}
