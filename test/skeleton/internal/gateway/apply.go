// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"strings"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/rules"
)

// Program runs one of the programs that write rules, by its name, with a
// text as its input, and gives back what it wrote.
type Program func(ctx context.Context, input, name string, arguments ...string) (string, error)

// Programs are those of a folder. Nothing else is looked for anywhere.
func Programs(folder string) Program {
	return func(ctx context.Context, input, name string, arguments ...string) (string, error) {
		command := exec.CommandContext(ctx, folder+"/"+name, arguments...)
		command.Stdin = strings.NewReader(input)
		var out, wrong bytes.Buffer
		command.Stdout, command.Stderr = &out, &wrong
		if err := command.Run(); err != nil {
			return "", fmt.Errorf("%s %s: %w: %s", name, strings.Join(arguments, " "), err, strings.TrimSpace(wrong.String()))
		}
		return out.String(), nil
	}
}

// Apply writes the rules of a policy and reads them back. The filter goes
// before the translation, so that at no moment something passes unjudged.
func Apply(ctx context.Context, run Program, p Policy, l Links, resolvers []netip.Addr) error {
	filter, size, translation := Filter(p, l, resolvers), Size(), Translation(p, l)
	for _, one := range []struct {
		text, name string
		arguments  []string
	}{
		{Six(), "ip6tables-restore", nil},
		{filter, "iptables-restore", nil},
		{size, "iptables-restore", nil},
		{translation, "iptables-restore", []string{"--noflush"}},
	} {
		if _, err := run(ctx, one.text, one.name, one.arguments...); err != nil {
			return err
		}
	}
	if err := same(ctx, run, "ip6tables-save", Six()); err != nil {
		return err
	}
	if err := same(ctx, run, "iptables-save", filter); err != nil {
		return err
	}
	for _, text := range []string{filter, size, translation} {
		if err := there(ctx, run, text); err != nil {
			return err
		}
	}
	return nil
}

// same reads the whole table filter back and compares it, rule by rule.
func same(ctx context.Context, run Program, save, wanted string) error {
	text, err := run(ctx, "", save, "-t", "filter")
	if err != nil {
		return err
	}
	got, err := rules.Parse(text)
	if err != nil {
		return fmt.Errorf("%s: %w", save, err)
	}
	want, err := rules.Parse(wanted)
	if err != nil {
		return fmt.Errorf("our own rules: %w", err)
	}
	if wrong := rules.Misplaced(want, got); len(wrong) > 0 {
		return fmt.Errorf("%s gives back other rules than were written: %s", save, strings.Join(wrong, "; "))
	}
	return nil
}

// there asks for each rule of a text with its options.
func there(ctx context.Context, run Program, text string) error {
	table := ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "*") {
			table = line[1:]
		}
		rule, ok := strings.CutPrefix(line, "-A ")
		if !ok {
			continue
		}
		if _, err := run(ctx, "", "iptables", append([]string{"-t", table, "--check"}, strings.Fields(rule)...)...); err != nil {
			return fmt.Errorf("a rule that was written is not there: %w", err)
		}
	}
	return nil
}

// Code runs one of the programs of a folder and gives the code that it ends
// with, whichever it is.
func Code(ctx context.Context, folder, name string, arguments ...string) (int, error) {
	err := exec.CommandContext(ctx, folder+"/"+name, arguments...).Run()
	var ended *exec.ExitError
	if errors.As(err, &ended) && ended.Exited() {
		return ended.ExitCode(), nil
	}
	return 0, err
}
