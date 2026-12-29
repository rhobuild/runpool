// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command publish does the only step of a release that writes. It takes the image and
// the files that were built and proved, and builds nothing. A release has six steps:
//
//  1. the tag of the version is annotated, verified by GitHub and on the commit of the run;
//  2. the image is in the registry, by its digest;
//  3. one attestation names the image and each file;
//  4. a draft of the release has the files and the text of the changelog;
//  5. the image has its tag, which is the version with no v;
//  6. the draft is published.
//
// Each step looks first whether it is done. So a release that was cut goes on when its
// job starts again, and what is there with another digest stops it.
//
// GitHub's action actions/attest does the third step, so the job calls this program
// before it and after it, with the same flags:
//
//	publish image -version v2.0.0 -digest sha256:DIGEST -layout IMAGE.tar -files FOLDER
//	publish release -version v2.0.0 -digest sha256:DIGEST -layout IMAGE.tar -files FOLDER
//
// The first call gives the output `subjects`, which is the file for the action, or
// nothing when the attestation is there already. The job skips the action then, since
// with no file it looks for subjects of its own. The second call stops when there is none.
//
//	publish rehearse …
//
// asks the same, writes nothing and says what a release would do.
//
// The rest comes from the environment that GitHub gives a job: GITHUB_REPOSITORY,
// GITHUB_SHA, GITHUB_WORKFLOW_REF, GITHUB_ACTOR, GITHUB_OUTPUT and RUNNER_TEMP. The job
// gives GITHUB_TOKEN itself, and no file, message or output has it.
//
// It ends with 0 when it did its part, with 1 when it stopped, and with 2 when it was
// called in a wrong way.
package main

import (
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM) //nolint:forbidigo // the first context of the program
	direct := http.DefaultTransport.(*http.Transport).Clone()
	direct.ResponseHeaderTimeout = 2 * time.Minute
	code := run(ctx, os.Args[1:], os.Getenv, direct, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, env func(string) string, transport http.RoundTripper, stdout, stderr io.Writer) int {
	hidden := secrets(env("GITHUB_ACTOR"), env("GITHUB_TOKEN"))
	stdout, stderr = without{stdout, hidden}, without{stderr, hidden}
	a, err := read(args, env, stderr)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "publish:", err)
		return 2
	}
	if err := a.publish(ctx, transport, stdout); err != nil {
		_, _ = fmt.Fprintln(stderr, "publish:", err)
		return 1
	}
	return 0
}

// asked is what a call wants, and where it runs.
type asked struct {
	verb                           string
	version, digest, layout, files string // of the flags
	changelog                      string
	repository, commit, workflow   string // of the job
	actor, outputs, temporaries    string
	credential                     credential
}

// credential gives the token of the job. It is a function, so nothing that prints a
// structure shows it. The product has a type for that, which no other module can import.
type credential func() string

func read(args []string, env func(string) string, stderr io.Writer) (asked, error) {
	var a asked
	if len(args) == 0 || args[0] != "image" && args[0] != "release" && args[0] != "rehearse" {
		return a, errors.New("the first word is image, release or rehearse")
	}
	a.verb = args[0]
	flags := flag.NewFlagSet("publish "+a.verb, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&a.version, "version", "", "the version, which is its tag, as v2.0.0")
	flags.StringVar(&a.digest, "digest", "", "the digest of the image that was proved, as sha256:DIGEST")
	flags.StringVar(&a.layout, "layout", "", "the image, a tar of the image layout")
	flags.StringVar(&a.files, "files", "", "a folder with the files of the release, and nothing else")
	flags.StringVar(&a.changelog, "changelog", "CHANGELOG.md", "the changelog, whose first heading is the version")
	if err := flags.Parse(args[1:]); err != nil {
		return a, err
	}
	if flags.NArg() > 0 {
		return a, fmt.Errorf("%q is no flag", flags.Arg(0))
	}
	var wrong []error
	flags.VisitAll(func(one *flag.Flag) {
		if one.Value.String() == "" {
			wrong = append(wrong, fmt.Errorf("it needs -%s, %s", one.Name, one.Usage))
		}
	})
	given := func(name string) string {
		value := env(name)
		if value == "" {
			wrong = append(wrong, fmt.Errorf("the environment has no %s: a job of GitHub has it, and the workflow gives GITHUB_TOKEN to the step", name))
		}
		return value
	}
	a.repository, a.commit, a.workflow = given("GITHUB_REPOSITORY"), given("GITHUB_SHA"), given("GITHUB_WORKFLOW_REF")
	a.actor, a.outputs, a.temporaries = given("GITHUB_ACTOR"), given("GITHUB_OUTPUT"), given("RUNNER_TEMP")
	token := given("GITHUB_TOKEN")
	a.credential = func() string { return token }
	return a, errors.Join(wrong...)
}

// without writes a text with no trace of the token. Nothing here puts it in a text, and
// this holds for what a service answers too.
type without struct {
	to     io.Writer
	hidden []string
}

func (w without) Write(text []byte) (int, error) {
	shown := string(text)
	for _, one := range w.hidden {
		shown = strings.ReplaceAll(shown, one, "***")
	}
	_, err := io.WriteString(w.to, shown)
	return len(text), err
}

// secrets are the forms in which the token goes over the wire: as GitHub takes it, as
// the registry takes it beside a name, and as ghcr.io gives it back.
func secrets(actor, token string) []string {
	if token == "" {
		return nil
	}
	return []string{token, base64.StdEncoding.EncodeToString([]byte(actor + ":" + token)), base64.StdEncoding.EncodeToString([]byte(token))}
}
