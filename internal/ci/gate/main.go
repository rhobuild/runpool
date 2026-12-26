// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command gate says whether each job that a job needs ended well, and names
// each one that did not.
//
// GitHub takes a job that was skipped for one that passed, and skips a job when
// one that it needs fails. So the job that a merge waits for runs always, and
// this command is its step:
//
//	if: always()
//	env:
//	  NEEDS: ${{ toJSON(needs) }}
//	run: go run ./internal/ci/gate -only-in-pull-request JOB
//
// A job that failed, was cancelled or was skipped does not pass. The one that
// the flag names may be skipped, and only outside a pull request.
//
// It ends with 0 when each job passed, with 1 when one did not, and with 2 when
// it could not tell. go run turns both into 1.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
)

func main() { os.Exit(run(os.Args[1:], os.Getenv, os.Stdout)) }

func run(args []string, env func(string) string, out io.Writer) int {
	flags := flag.NewFlagSet("gate", flag.ContinueOnError)
	flags.SetOutput(out)
	only := flags.String("only-in-pull-request", "", "the `job` that another event may skip")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	needs, err := read(env("NEEDS"))
	if err == nil {
		err = known(needs, *only, env("GITHUB_EVENT_NAME"), flags.Args())
	}
	if err != nil {
		say(out, "::error::the gate could not tell how the jobs ended: %v", err)
		return 2
	}
	code := 0
	for _, name := range slices.Sorted(maps.Keys(needs)) {
		switch result := needs[name]; {
		case result == "success":
			say(out, "%s: success", name)
		case result == "skipped" && name == *only && env("GITHUB_EVENT_NAME") != "pull_request":
			say(out, "%s: skipped, since it judges a pull request alone", name)
		default:
			say(out, "::error::the job %s ended as %q and did not pass", name, result)
			code = 1
		}
	}
	return code
}

// read takes the result of each job from what GitHub says of them.
func read(text string) (map[string]string, error) {
	var said map[string]struct{ Result string }
	if err := json.NewDecoder(strings.NewReader(text)).Decode(&said); err != nil {
		return nil, fmt.Errorf("read NEEDS: %w", err)
	}
	if len(said) == 0 {
		return nil, errors.New("NEEDS has no job")
	}
	results := map[string]string{}
	for name, job := range said {
		results[name] = job.Result
	}
	return results, nil
}

// known refuses a call that would accept more, or judge less, than it says.
func known(needs map[string]string, only, event string, rest []string) error {
	switch _, needed := needs[only]; {
	case len(rest) > 0:
		return fmt.Errorf("it takes no argument, and got %q", rest)
	case event == "":
		return errors.New("GITHUB_EVENT_NAME is not set")
	case only != "" && !needed:
		return fmt.Errorf("there is no job %s in NEEDS", only)
	}
	return nil
}

func say(out io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(out, format+"\n", args...) // the code says it too
}
