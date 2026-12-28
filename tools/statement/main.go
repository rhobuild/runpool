// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command statement writes what a release says of its proof: which engines judged its two
// images, with which one the controller took a job from GitHub, which files go with them,
// and with which GitHub its calls were tried.
//
//	go run ./tools/statement -version v2.0.0 -commit SHA -controller IMAGE@DIGEST -capsule IMAGE@DIGEST \
//	  -files FOLDER -proofs FOLDER -controller-platforms "amd64 arm64" -capsule-platforms "amd64 arm64" > release.json
//
// The folder of the proofs has the artifact of each machine of tools/cell and the one of
// the end-to-end workload, each in a folder with its name. It writes nothing unless each
// is there and is of these two images.
//
// It asks GitHub for one run of this repository, by GITHUB_REPOSITORY and
// GITHUB_TOKEN, which needs to read Actions and to write nothing.
//
// With -verify it writes nothing, and ends with 1 unless a statement is of these images
// and of the files of that folder, and has every proof:
//
//	go run ./tools/statement -version v2.0.0 -commit SHA -controller IMAGE@DIGEST -capsule IMAGE@DIGEST \
//	  -files FOLDER -verify release.json
package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/rhobuild/runpool/v2/tools/cell"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM) //nolint:forbidigo // the first context of the program
	defer stop()
	var of cell.Release
	flag.StringVar(&of.Version, "version", "", "the tag of the release")
	flag.StringVar(&of.Commit, "commit", "", "the commit that the images were built from")
	flag.StringVar(&of.Controller, "controller", "", "the image of the controller, by its digest")
	flag.StringVar(&of.Capsule, "capsule", "", "the image of the capsule, by its digest")
	files := flag.String("files", "", "the folder with the standalone artifacts of the release, and nothing else")
	proofs := flag.String("proofs", "", "the folder with the artifact of each proof")
	controller := flag.String("controller-platforms", "", "the architectures that the registry has of the controller")
	capsule := flag.String("capsule-platforms", "", "the architectures that the registry has of the capsule")
	statement := flag.String("verify", "", "the statement to verify, in place of writing one")
	flag.Parse()
	if flag.NArg() > 0 || *files == "" || (*proofs == "") == (*statement == "") {
		flag.Usage()
		os.Exit(2)
	}
	var err error
	if *statement != "" {
		err = verify(of, *statement, *files)
	} else {
		err = write(ctx, of, *files, *proofs, map[string][]string{"controller": strings.Fields(*controller), "capsule": strings.Fields(*capsule)})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "statement:", err)
		os.Exit(1)
	}
}

// write gives the statement of a release.
func write(ctx context.Context, of cell.Release, files, proofs string, platforms map[string][]string) error {
	published, err := sums(os.DirFS(files))
	if err != nil {
		return err
	}
	last, err := lastRun(ctx, http.DefaultClient, cmp.Or(os.Getenv("GITHUB_API_URL"), "https://api.github.com"),
		os.Getenv("GITHUB_REPOSITORY"), os.Getenv("GITHUB_TOKEN"))
	if err != nil {
		return err
	}
	text, err := stated(of, cell.All, found{proofs: os.DirFS(proofs), platforms: platforms, files: published,
		github: GitHub{Simulated: simulated, Real: last}})
	if err == nil {
		_, err = fmt.Println(string(text))
	}
	return err
}

// verify holds a statement to what is about to be published.
func verify(of cell.Release, statement, files string) error {
	text, err := os.ReadFile(statement)
	if err != nil {
		return err
	}
	published, err := sums(os.DirFS(files))
	if err != nil {
		return err
	}
	return verified(text, of, cell.All, published)
}
