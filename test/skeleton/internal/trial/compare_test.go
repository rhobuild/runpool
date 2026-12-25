// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
)

// leave writes in a folder what two jobs leave that did the same.
func leave(t *testing.T, folder string) {
	t.Helper()
	var bridges strings.Builder
	for _, bridge := range job.Bridges {
		fmt.Fprintf(&bridges, "-A FORWARD -o %s -j ACCEPT\n", bridge)
	}
	for at, writer := range []string{job.Static, job.Distro} {
		put(t, folder, job.WriterFile+"-"+writer, writer)
		put(t, folder, "version-"+writer, "iptables of "+writer)
		// The engine of the machine gives each container other ports.
		resolver := ":DOCKER_OUTPUT - [0:0]\n-A DOCKER_OUTPUT -p tcp -j DNAT --to-destination 127.0.0.11:4000" + fmt.Sprint(at) + "\n"
		for _, reader := range []string{job.Static, job.Distro} {
			put(t, folder, job.RulesFile(writer, reader, job.Four), "*filter\n:FORWARD DROP [0:0]\n"+bridges.String()+"COMMIT\n*nat\n"+resolver+"COMMIT\n")
			put(t, folder, job.RulesFile(writer, reader, job.Six), "*filter\n:FORWARD DROP [0:0]\n-A FORWARD -o "+job.SixBridge+" -j ACCEPT\nCOMMIT\n")
			put(t, folder, job.RulesFile(writer, reader, job.Ours), "*filter\n:FORWARD DROP [0:0]\n-A FORWARD -s 10.0.0.0/8 -i up0 -j DROP\nCOMMIT\n")
		}
	}
}

func put(t *testing.T, folder, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTheTwoProgramsAreCompared(t *testing.T) {
	change := func(name, from, to string) func(*testing.T, string) {
		return func(t *testing.T, folder string) {
			text, err := os.ReadFile(filepath.Join(folder, name))
			if err != nil || !strings.Contains(string(text), from) {
				t.Fatalf("%s has no %q, %v", name, from, err)
			}
			put(t, folder, name, strings.ReplaceAll(string(text), from, to))
		}
	}
	remove := func(name string) func(*testing.T, string) {
		return func(t *testing.T, folder string) {
			if err := os.Remove(filepath.Join(folder, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	four := job.RulesFile(job.Static, job.Distro, job.Four)
	for _, test := range []struct {
		name   string
		change func(*testing.T, string)
		lines  map[string]string
	}{
		{"they say the same", func(*testing.T, string) {}, nil},
		{"one rule is another, as the second reads it", change(four, "-o skel2", "-o skel9"), map[string]string{result.RulesFour: result.No}},
		{"one policy is another", change(job.RulesFile(job.Distro, job.Static, job.Six), "DROP", "ACCEPT"), map[string]string{result.RulesSix: result.No}},
		{"neither has a network", func(t *testing.T, folder string) {
			for _, writer := range []string{job.Static, job.Distro} {
				for _, reader := range []string{job.Static, job.Distro} {
					change(job.RulesFile(writer, reader, job.Four), "skel4", "other")(t, folder)
				}
			}
		}, map[string]string{result.RulesFour: result.Unjudged}},
		{"a text was cut", change(four, "COMMIT\n", ""), map[string]string{result.RulesFour: result.No}},
		{"no Docker used ours", remove(job.WriterFile + "-" + job.Static), map[string]string{result.Writer: result.No}},
		{"the gateway's rule is another", change(job.RulesFile(job.Static, job.Distro, job.Ours), "-j DROP", "-j ACCEPT"),
			map[string]string{result.RulesOurs: result.No}},
		{"the gateway wrote none", remove(job.RulesFile(job.Static, job.Static, job.Ours)),
			map[string]string{result.RulesOurs: result.Unjudged, result.RuleAbsent: result.Unjudged}},
		{"a job ended before it left its rules", remove(job.RulesFile(job.Distro, job.Static, job.Four)), map[string]string{result.RulesFour: result.Unjudged}},
		{"nobody knows Ubuntu's version", remove("version-" + job.Distro), map[string]string{result.Ubuntu: result.No}},
	} {
		t.Run(test.name, func(t *testing.T) {
			folder := t.TempDir()
			leave(t, folder)
			test.change(t, folder)
			lines := compareRules(folder)
			if len(lines) != 6 {
				t.Errorf("%d lines", len(lines))
			}
			for _, line := range lines {
				want := test.lines[line.Name]
				if want == "" {
					want = result.Yes
					if line.Name == result.Ubuntu {
						want = result.Told
					}
				}
				if line.Answer != want {
					t.Errorf("%+v, and not %s", line, want)
				}
			}
		})
	}
}
