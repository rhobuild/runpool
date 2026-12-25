// Command report-run tells the repository that a scheduled run failed.
//
// Nobody waits for a scheduled run, and GitHub writes only to the last
// person who changed its cron line. So a workflow that fails on its
// schedule has one issue: the first failure opens it, each later one adds
// a comment, and it closes when the workflow passes on `main`.
//
// It asks GitHub for the run by its identifier and takes nothing else from
// the event that started it. The token comes from GITHUB_TOKEN and needs
// to read Actions and to write issues.
//
// Usage:
//
//	go run ./internal/ci/report-run -repository rhobuild/runpool -run 50837981250
package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"
)

func main() {
	repository := flag.String("repository", "", "repository of the run, as owner/name")
	id := flag.Int64("run", 0, "identifier of a finished run")
	flag.Parse()
	if *repository == "" || *id == 0 || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}

	ctx, stop := context.WithTimeout(context.Background(), time.Minute)
	defer stop()
	gh := github{
		client:     http.DefaultClient,
		repository: cmp.Or(os.Getenv("GITHUB_API_URL"), "https://api.github.com") + "/repos/" + *repository,
		token:      os.Getenv("GITHUB_TOKEN"),
	}
	done, err := report(ctx, gh, *id)
	if err != nil {
		fmt.Fprintln(os.Stderr, "report-run:", err)
		os.Exit(1)
	}
	fmt.Println(done)
}
