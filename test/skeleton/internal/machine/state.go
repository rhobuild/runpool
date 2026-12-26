// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package machine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// State is what the machine says of itself: each line with the name of what
// said it. The order of the lines of a firewall is a part of what they mean.
type State []string

// questions are the programs that tell the state.
var questions = [][]string{
	{"ip", "-oneline", "link", "show"},
	{"ip", "-oneline", "address", "show"},
	{"ip", "-4", "route", "show", "table", "all"},
	{"ip", "-6", "route", "show", "table", "all"},
	{"ip", "-4", "rule", "show"},
	{"ip", "-6", "rule", "show"},
	{"iptables-save"},
	{"ip6tables-save"},
	{"nft", "list", "ruleset"},
	{"docker", "ps", "--all", "--format", "{{.Names}} {{.Image}}"},
	{"docker", "network", "ls", "--format", "{{.Name}} {{.Driver}}"},
	{"docker", "volume", "ls", "--format", "{{.Name}}"},
}

// settings is where the kernel shows how its network is set, and counted a
// file in it that is no setting: the kernel counts in it.
const (
	settings = "/proc/sys/net"
	counted  = "netfilter/nf_conntrack_count"
)

// ReadState asks for the whole state.
func (m Machine) ReadState(ctx context.Context) (State, error) {
	var state State
	for _, question := range questions {
		out, err := m.Do(ctx, question[0], question[1:]...)
		if err != nil {
			return nil, err
		}
		state = append(state, still(strings.Join(question, " "), out)...)
	}
	values, err := readSettings(settings)
	return append(state, values...), err
}

// moving is what changes with no hand on it: counters, and the time that an
// address or a route has left.
var moving = regexp.MustCompile(`\[\d+:\d+\]|packets \d+ bytes \d+|\b\d+sec\b`)

// still gives the lines of an answer without what moves.
func still(name, text string) []string {
	var lines []string
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line != "" && line[0] != '#' {
			lines = append(lines, name+": "+moving.ReplaceAllString(line, "~"))
		}
	}
	return lines
}

func readSettings(root string) ([]string, error) {
	var lines []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // An interface went while its folder was read.
		}
		name := strings.TrimPrefix(path, root+"/")
		if err != nil || entry.IsDir() || name == counted {
			return err
		}
		value, err := os.ReadFile(path)
		if err != nil {
			return nil // Some can be written alone, and some have just gone.
		}
		lines = append(lines, name+": "+strings.Join(strings.Fields(string(value)), " "))
		return nil
	})
	if err == nil && len(lines) == 0 {
		err = fmt.Errorf("%s holds no setting", root)
	}
	return lines, err
}

// Changes gives what one state has and the other has not, with a sign before
// each line. The same lines in another order are a change too.
func Changes(before, after State) []string {
	var changes []string
	for _, line := range missing(after, before) {
		changes = append(changes, "- "+line)
	}
	for _, line := range missing(before, after) {
		changes = append(changes, "+ "+line)
	}
	if len(changes) == 0 && !slices.Equal(before, after) {
		changes = append(changes, "the same lines, in another order")
	}
	return changes
}

// missing gives the lines of wanted that lines has not, each as many times as
// it lacks.
func missing(lines, wanted State) []string {
	count := make(map[string]int)
	for _, line := range lines {
		count[line]++
	}
	var lacks []string
	for _, line := range wanted {
		if count[line]--; count[line] < 0 {
			lacks = append(lacks, line)
		}
	}
	return lacks
}

// settleTime is how long the kernel has to put away what is no longer used.
const settleTime = time.Minute

// Settled reads the state again and again until it is as it was, and gives
// what is left when there is no time.
func (m Machine) Settled(ctx context.Context, before State) ([]string, error) {
	end := time.Now().Add(settleTime)
	for {
		after, err := m.ReadState(ctx)
		if err != nil {
			return nil, err
		}
		changes := Changes(before, after)
		if len(changes) == 0 || time.Now().After(end) {
			return changes, nil
		}
		if err := Pause(ctx, 2*time.Second); err != nil {
			return nil, err
		}
	}
}

// AtRest reads the state until two readings, one after the other, are the same. The
// kernel tells up to a second later that the last container of a bridge has gone, so a
// first reading that comes too soon has what no later one has.
func (m Machine) AtRest(ctx context.Context) (State, error) { return atRest(ctx, m.ReadState) }

func atRest(ctx context.Context, read func(context.Context) (State, error)) (State, error) {
	end := time.Now().Add(settleTime)
	last, err := read(ctx)
	for err == nil {
		if err := Pause(ctx, 2*time.Second); err != nil {
			return nil, err
		}
		var next State
		if next, err = read(ctx); err != nil {
			break
		}
		changes := Changes(last, next)
		if len(changes) == 0 {
			return next, nil
		}
		if time.Now().After(end) {
			return nil, fmt.Errorf("the machine is not at rest after %s: %s", settleTime, strings.Join(changes, "; "))
		}
		last = next
	}
	return nil, err
}

// Emulators lists what the kernel starts by another program, which is how a
// machine runs what is made for another architecture.
func Emulators(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // The kernel was never asked for any.
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if name := entry.Name(); name != "register" && name != "status" {
			names = append(names, name)
		}
	}
	return names, nil
}
