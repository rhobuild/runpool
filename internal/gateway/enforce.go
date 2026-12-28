// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// program runs one of the programs that write and tell rules, with a text as its input,
// and gives what it wrote.
type program func(ctx context.Context, input, name string, arguments ...string) (string, error)

// programs are those of a folder. Nothing is looked for anywhere else.
func programs(folder string) program {
	return func(ctx context.Context, input, name string, arguments ...string) (string, error) {
		command := exec.CommandContext(ctx, filepath.Join(folder, name), arguments...)
		var out, wrong bytes.Buffer
		command.Stdin, command.Stdout, command.Stderr = strings.NewReader(input), &out, &wrong
		if err := command.Run(); err != nil {
			return "", fmt.Errorf("%s: %w: %s", strings.Join(append([]string{name}, arguments...), " "), err, strings.TrimSpace(wrong.String()))
		}
		return out.String(), nil
	}
}

// install writes the rules of a gateway that has none, and reads them back.
func install(ctx context.Context, run program, all []table) error {
	for _, t := range all {
		var beside []string
		if t.shared {
			beside = []string{"--noflush"}
		}
		if _, err := run(ctx, t.text, t.family+"-restore", beside...); err != nil {
			return err
		}
	}
	return inForce(ctx, run, all)
}

// renew brings the rules of a gateway to those of another policy, unless the one in force was
// asked for later. Two programs may read the same order at once, and then the kernel does the
// step of one of them alone.
func renew(ctx context.Context, run program, next plan) error {
	said, err := run(ctx, "", "iptables-save", "-t", "filter")
	if err != nil {
		return err
	}
	before, err := order(said)
	if err != nil {
		return err
	}
	mine := next.policy.Asked
	// An order from after now is of a clock that was set back since, and does not count.
	if before == mine || before > mine && before <= time.Now().UnixNano() {
		return errors.New("the policy in force is no older than this one")
	}
	if _, err := run(ctx, renewal(before, next.policy, next.links), "iptables-restore", "--noflush"); err != nil {
		return err
	}
	return inForce(ctx, run, next.tables)
}

// order finds when the policy in force was asked for in the text of iptables-save.
func order(said string) (at int64, err error) {
	for _, line := range lines(said) {
		if _, err := fmt.Sscanf(line, ":"+asked, &at); err == nil {
			return at, nil
		}
	}
	return 0, errors.New("the rules do not say when their policy was asked for")
}

// inForce says in what the kernel does not hold the rules, or nothing.
func inForce(ctx context.Context, run program, all []table) error {
	for _, t := range all {
		said, err := run(ctx, "", t.family+"-save", "-t", t.name)
		if err != nil {
			return err
		}
		if wrong := t.differs(said); wrong != "" {
			return fmt.Errorf("the table %s of %s is not in force: %s", t.name, t.family, wrong)
		}
	}
	return nil
}

// differs says in what the text of iptables-save is not the table, or nothing.
func (t table) differs(said string) string {
	want, got := lines(t.text), lines(said)
	if t.shared {
		got = slices.DeleteFunc(got, func(line string) bool { return !slices.Contains(want, line) })
	}
	for at := range max(len(want), len(got)) {
		if one, other := lineAt(want, at), lineAt(got, at); one != other {
			return fmt.Sprintf("in the place of %q there is %q", one, other)
		}
	}
	return ""
}

func lineAt(all []string, at int) string {
	if at < len(all) {
		return all[at]
	}
	return ""
}

// lines are the chains and the rules of a text, without counters and remarks. A table is
// written in the order in which iptables-save tells it: the chains of the kernel, then ours
// by their names, and the rules of each in the same order.
func lines(text string) []string {
	var all []string
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, ":") || strings.HasPrefix(line, "-") {
			line, _, _ = strings.Cut(line, " [")
			all = append(all, line)
		}
	}
	return all
}
