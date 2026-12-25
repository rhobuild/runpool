// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/rules"
)

// resolverChains are written into a capsule by the engine of the machine, for
// its own resolver. Neither of the two programs wrote them, and their ports
// are others in every container.
var resolverChains = []string{"DOCKER_OUTPUT", "DOCKER_POSTROUTING"}

// compareRules gives the answers on the two iptables, from the texts that the
// two jobs left in a folder.
func compareRules(folder string) []result.Line {
	of := func(name string, ask func(string) (string, error)) result.Line {
		seen, err := ask(folder)
		return result.Of(name, seen, err)
	}
	lines := []result.Line{
		of(result.Writer, writers),
		of(result.RulesFour, func(folder string) (string, error) { return dockerRules(folder, job.Four) }),
		of(result.RulesSix, func(folder string) (string, error) { return dockerRules(folder, job.Six) }),
		of(result.RulesOurs, gatewayBoth),
		of(result.RuleAbsent, func(folder string) (string, error) {
			// The program that left these texts asked first, and leaves none
			// when an answer is another. What they say is another question.
			_, err := gatewaySets(folder)
			return "both end with 1 for a rule that is not there, and with 0 for each one that is", err
		}),
	}
	version, err := os.ReadFile(filepath.Join(folder, "version-"+job.Distro))
	if err != nil {
		return append(lines, result.Of(result.Ubuntu, "", err))
	}
	return append(lines, told(result.Ubuntu, strings.TrimSpace(string(version))))
}

func writers(folder string) (string, error) {
	for _, writer := range []string{job.Static, job.Distro} {
		if _, err := os.Stat(filepath.Join(folder, job.WriterFile+"-"+writer)); err != nil {
			return "", fmt.Errorf("no Docker wrote its rules with the iptables of %s: %w", writer, err)
		}
	}
	version, err := os.ReadFile(filepath.Join(folder, "version-"+job.Static))
	return "one Docker wrote with " + strings.TrimSpace(string(version)) + ", the other with Ubuntu's", err
}

// dockerRules compares what the two programs wrote, as each of the two reads
// it: one that reads wrong what it wrote wrong would hide its own fault.
func dockerRules(folder, kind string) (string, error) {
	var seen []string
	for _, reader := range []string{job.Static, job.Distro} {
		ours, err := readRules(folder, job.RulesFile(job.Static, reader, kind))
		if err != nil {
			return "", err
		}
		theirs, err := readRules(folder, job.RulesFile(job.Distro, reader, kind))
		if err != nil {
			return "", err
		}
		if err := names(theirs, kind); err != nil {
			return "", err
		}
		if err := differ(rules.Differences(ours, theirs)); err != nil {
			return "", fmt.Errorf("read by %s, %d and %d rules: %w", reader, ours.Rules(), theirs.Rules(), err)
		}
		seen = append(seen, fmt.Sprintf("%d rules in %d chains as %s reads them", ours.Rules(), len(ours), reader))
	}
	return "the same: " + strings.Join(seen, ", "), nil
}

// names asks that the rules speak of the networks that the job made. Two
// empty texts are the same too.
func names(set rules.Set, kind string) error {
	wanted := job.Bridges
	if kind == job.Six {
		wanted = []string{job.SixBridge}
	}
	var text strings.Builder
	for _, chain := range set {
		text.WriteString(strings.Join(chain.Rules, "\n") + "\n")
	}
	for _, bridge := range wanted {
		if !strings.Contains(text.String(), bridge) {
			return fmt.Errorf("no rule that Ubuntu's iptables wrote is for %s: %w", bridge, result.ErrNoControl)
		}
	}
	return nil
}

// gatewaySets are the rules of the gateway, as each program read back what it
// wrote.
func gatewaySets(folder string) ([]rules.Set, error) {
	var sets []rules.Set
	for _, program := range []string{job.Static, job.Distro} {
		set, err := readRules(folder, job.RulesFile(job.Static, program, job.Ours))
		if err != nil {
			return nil, err
		}
		if set.Rules() == 0 {
			return nil, fmt.Errorf("%s shows no rule of the gateway: %w", program, result.ErrNoControl)
		}
		sets = append(sets, set)
	}
	return sets, nil
}

func gatewayBoth(folder string) (string, error) {
	sets, err := gatewaySets(folder)
	if err != nil {
		return "", err
	}
	if err := differ(rules.Misplaced(sets[0], sets[1])); err != nil {
		return "", err
	}
	alike := "word for word"
	if len(rules.Differences(sets[0], sets[1])) > 0 {
		alike = "with some options written in another way"
	}
	return fmt.Sprintf("%d rules in the same places, %s", sets[0].Rules(), alike), nil
}

// readRules reads one text of the jobs. One that is not there says nothing of
// the rules: its job ended before it left it, and its log says why.
func readRules(folder, name string) (rules.Set, error) {
	text, err := os.ReadFile(filepath.Join(folder, name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("no job left %s: %w", name, result.ErrNoControl)
	}
	if err != nil {
		return nil, err
	}
	set, err := rules.Parse(string(text))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return set.Without(resolverChains...), nil
}

func differ(differences []string) error {
	if len(differences) == 0 {
		return nil
	}
	const most = 8
	return errors.New(fmt.Sprintf("%d differences: ", len(differences)) + strings.Join(differences[:min(len(differences), most)], "; "))
}
