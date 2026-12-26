// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command statement writes what a release says of its proof: which engines judged its
// two images, and with which GitHub its calls were tried.
//
//	go run ./internal/ci/statement -version v2.0.0 -commit SHA \
//	  -controller IMAGE@DIGEST -capsule IMAGE@DIGEST -engines FOLDER > release.json
//
// The folder has the artifact of each machine of check/cell, in a folder with its
// name. It writes nothing unless each machine is there and judged these two images.
//
// It asks GitHub for one run of this repository, by GITHUB_REPOSITORY and
// GITHUB_TOKEN, which needs to read Actions and to write nothing.
package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/rhobuild/runpool/v2/check/cell"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM) //nolint:forbidigo // the first context of the program
	defer stop()
	var of cell.Release
	flag.StringVar(&of.Version, "version", "", "the tag of the release")
	flag.StringVar(&of.Commit, "commit", "", "the commit that the images were built from")
	flag.StringVar(&of.Controller, "controller", "", "the image of the controller, by its digest")
	flag.StringVar(&of.Capsule, "capsule", "", "the image of the capsule, by its digest")
	engines := flag.String("engines", "", "the folder with the artifact of each machine")
	flag.Parse()
	if flag.NArg() > 0 || *engines == "" {
		flag.Usage()
		os.Exit(2)
	}
	text, err := write(ctx, of, *engines)
	if err != nil {
		fmt.Fprintln(os.Stderr, "statement:", err)
		os.Exit(1)
	}
	fmt.Println(string(text))
}

// write gives the statement of a release.
func write(ctx context.Context, of cell.Release, engines string) ([]byte, error) {
	last, err := lastRun(ctx, http.DefaultClient, cmp.Or(os.Getenv("GITHUB_API_URL"), "https://api.github.com"),
		os.Getenv("GITHUB_REPOSITORY"), os.Getenv("GITHUB_TOKEN"))
	if err != nil {
		return nil, err
	}
	return stated(of, cell.All, os.DirFS(engines), GitHub{Simulated: simulated, Real: last})
}
