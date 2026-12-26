// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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

// renew brings the rules of a gateway to those of another policy, unless they are the same.
func renew(ctx context.Context, run program, text string, all []table) error {
	if inForce(ctx, run, all) == nil {
		return nil
	}
	if _, err := run(ctx, text, "iptables-restore", "--noflush"); err != nil {
		return err
	}
	return inForce(ctx, run, all)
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
