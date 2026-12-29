// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"bytes"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/rhobuild/runpool/v2/internal/version"
)

// TestWhatIsTypedWronglyEndsWithTwo, on the program and on each of its commands, and nothing works then. The
// answer says whose help to read, and repeats no more of it than the name of an option that is not there: the
// rest may be a secret.
func TestWhatIsTypedWronglyEndsWithTwo(t *testing.T) {
	const secret = "a-made-up-token"
	typed := [][]string{
		{"help"}, {"help", "serve"}, {"completion", "bash"}, {"__complete"}, {"__complete", secret}, {"--version", "__completeNoDesc", secret},
		{"--version", "serve"}, {"--config", secret, "serve"}, {"--", "serve"}, {"-"},
	}
	of := []string{""} // the program itself
	for _, command := range silent().commands() {
		of = append(of, command.Name())
	}
	for _, name := range of {
		for _, words := range [][]string{
			{secret}, {""}, {"--", secret}, {"--", "--" + secret},
			{"--jsn"}, {"--jsn", secret}, {"--jsn=" + secret}, {"---" + secret}, {"--help=" + secret}, {"--version=" + secret},
			{"-" + secret}, {"-h=" + secret}, {"-h" + secret}, {"-test." + secret},
			{"--help", secret}, {"-h", "--", "--" + secret},
		} {
			if name != "" {
				words = append([]string{name}, words...)
			}
			typed = append(typed, words)
		}
	}
	for _, words := range typed {
		usage := "\nrun 'docker compose run --rm runpool --help' for its usage\n"
		if slices.Contains(of[1:], words[0]) {
			usage = "\nrun 'docker compose run --rm runpool " + words[0] + " --help' for its usage\n"
		}
		var out, errs bytes.Buffer
		c := Command{Out: &out, Err: &errs}
		commands := c.commands()
		for _, command := range commands {
			command.RunE = func(*cobra.Command, []string) error {
				t.Errorf("%q: %s works", words, command.Name())
				return ended(done)
			}
		}
		code := c.run(t.Context(), words, commands...)
		unknown := strings.HasPrefix(words[len(words)-1], "--jsn")
		if says := errs.String(); code != 2 || out.Len() > 0 || !strings.HasPrefix(says, "runpool: ") || !strings.HasSuffix(says, usage) ||
			strings.Contains(says, secret) || unknown && !strings.Contains(says, "--jsn") {
			t.Errorf("%q ends with %d and says %q %q", words, code, &out, says)
		}
	}
}

// TestTheHelpListsWhatCanBeTyped and nothing else, such as what Cobra adds by itself. It comes also when nothing
// is typed.
func TestTheHelpListsWhatCanBeTyped(t *testing.T) {
	for _, words := range [][]string{{}, {"--help"}, {"-h"}} {
		var out, errs bytes.Buffer
		c := Command{Out: &out, Err: &errs}
		code := c.Run(t.Context(), words)
		_, list, _ := strings.Cut(out.String(), "Commands:\n")
		list, _, _ = strings.Cut(list, "\n\n")
		var names []string
		for line := range strings.Lines(list) {
			name := strings.Fields(line)[0]
			names = append(names, name)
			if code := silent().Run(t.Context(), []string{name, "--help"}); code != 0 {
				t.Errorf("the help of %s ends with %d", name, code)
			}
		}
		if code != 0 || errs.Len() > 0 || !slices.Equal(names, []string{"doctor", "migrate", "serve", "status", "uninstall"}) {
			t.Errorf("%q ends with %d, lists %q and says %q:\n%s", words, code, names, &errs, &out)
		}
	}
}

// TestTheVersionSaysWhichProgramRuns: whoever reports a fault gives it, and it leads to the source. A program
// that was built with no history of it, as by "go install", says so.
func TestTheVersionSaysWhichProgramRuns(t *testing.T) {
	for commit, says := range map[string]string{"0123abc": "0123abc", "": "unknown"} {
		var out bytes.Buffer
		c := Command{Out: &out, Version: version.Info{Version: "v2.0.0-rc.1", Commit: commit}}
		code := c.Run(t.Context(), []string{"--version"})
		if want := "runpool v2.0.0-rc.1, commit " + says + ", " + runtime.GOOS + "/" + runtime.GOARCH + "\n"; code != 0 || out.String() != want {
			t.Errorf("it ends with %d and says %q; want %q", code, &out, want)
		}
	}
}
