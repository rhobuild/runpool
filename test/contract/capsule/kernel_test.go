// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// questions are the programs that tell what the network of a machine is.
var questions = [][]string{
	{"ip", "-oneline", "link", "show"},
	{"ip", "-oneline", "address", "show"},
	{"ip", "-4", "route", "show", "table", "all"},
	{"ip", "-6", "route", "show", "table", "all"},
	{"ip", "-4", "rule", "show"},
	{"ip", "-6", "rule", "show"},
	{"nft", "list", "ruleset"},
}

const (
	// kept is where the kernel shows how its network is set, and counted a file of it that is
	// no setting.
	kept    = "/proc/sys/net"
	counted = kept + "/netfilter/nf_conntrack_count"
	// settles is how long the kernel has to put away what nobody uses any more.
	settles = time.Minute
)

// moving is what changes with no hand on it: counters, and the time that an address or a
// route has left.
var moving = regexp.MustCompile(`packets \d+ bytes \d+|\b\d+sec\b`)

// reading gives how the network of this machine is, in lines whose order says something too.
func reading(t *testing.T) []string {
	t.Helper()
	var all []string
	for _, question := range questions {
		said, err := root("", question...)
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(said) {
			if line = strings.TrimSpace(line); line != "" && line[0] != '#' {
				all = append(all, strings.Join(question, " ")+": "+moving.ReplaceAllString(line, "~"))
			}
		}
	}
	err := filepath.WalkDir(kept, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // An interface left while its folder was read.
		}
		if err != nil || entry.IsDir() || path == counted {
			return err
		}
		if value, err := os.ReadFile(path); err == nil { // Some can be written alone, and some have just left.
			all = append(all, path+": "+strings.Join(strings.Fields(string(value)), " "))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// rested gives the network once two readings are the same: the kernel tells up to a second
// later that the last container of a bridge has left.
func rested(t *testing.T) []string {
	t.Helper()
	last := reading(t)
	comesTo(t, "the network of this machine does not come to rest", func() ([]string, []string) {
		was := last
		last = reading(t)
		return was, last
	})
	return last
}

// comesBack holds the network to what it was.
func comesBack(t *testing.T, before []string) {
	t.Helper()
	comesTo(t, "the network of this machine is not what it was", func() ([]string, []string) { return before, reading(t) })
}

// comesTo reads until both readings are the same, and tells how they differ when they do not.
func comesTo(t *testing.T, why string, read func() (was, is []string)) {
	t.Helper()
	for end := time.Now().Add(settles); ; {
		time.Sleep(2 * time.Second) //nolint:forbidigo // the kernel says nothing when it is done
		was, is := read()
		if slices.Equal(was, is) {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("%s. %s", why, differ(was, is))
		}
	}
}

// differ says what two readings that are not the same have of their own.
func differ(was, is []string) string {
	gone, come := without(was, is), without(is, was)
	if len(gone)+len(come) > 0 {
		return fmt.Sprintf("It had, and has not:\n%s\nIt has, and had not:\n%s", strings.Join(gone, "\n"), strings.Join(come, "\n"))
	}
	at := 0
	for was[at] == is[at] {
		at++
	}
	return fmt.Sprintf("It has the same lines in another order. The first that moved was\n%s\nand there is now\n%s", was[at], is[at])
}

// without gives the lines of one reading that the other has not, or has fewer times: a rule
// that is there twice is told like one that is new.
func without(lines, others []string) (more []string) {
	has := map[string]int{}
	for _, line := range others {
		has[line]++
	}
	for _, line := range lines {
		if has[line]--; has[line] < 0 {
			more = append(more, line)
		}
	}
	return more
}
