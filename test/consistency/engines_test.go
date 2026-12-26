// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package consistency

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/check/cell"
)

// pageOfChecks tells the jobs of GitHub, and so the engines that they install.
const pageOfChecks = "docs/maintainers/ci.md"

// lockedEngines gives the version of Docker Engine that the reviewed lock selects
// for each platform of a release.
func lockedEngines(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(repoPath("build", "platform.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	var lock struct {
		Platforms []struct {
			Policy struct {
				Arch         string `json:"arch"`
				TargetEngine string `json:"target_engine"`
			} `json:"policy"`
		} `json:"platforms"`
	}
	if err := json.Unmarshal(raw, &lock); err != nil {
		t.Fatal(err)
	}
	if len(lock.Platforms) == 0 {
		t.Fatal("build/platform.lock.json names no platform at all, so this proves nothing")
	}
	locked := map[string]bool{}
	for _, p := range lock.Platforms {
		if p.Policy.TargetEngine == "" {
			t.Fatalf("the %s entry names no target engine, so this proves nothing about it", p.Policy.Arch)
		}
		locked[p.Policy.TargetEngine] = true
	}
	return slices.Sorted(maps.Keys(locked))
}

// TestDocumentedEngineVersionsMatchTheirSource: the pages repeat the version that
// the lock selects, and the one of the checks those of check/cell. A repeated one
// outlives the change of its source unless something compares them. Decision records
// are left out: each tells of its day, and a newer version in one would falsify it.
func TestDocumentedEngineVersionsMatchTheirSource(t *testing.T) {
	locked := lockedEngines(t)
	checked := slices.Clone(locked)
	for _, c := range cell.All {
		if !slices.Contains(checked, c.Engine) {
			checked = append(checked, c.Engine)
		}
	}
	var majors []string
	for _, engine := range checked {
		major, _, _ := strings.Cut(engine, ".")
		majors = append(majors, regexp.QuoteMeta(major))
	}
	version := regexp.MustCompile(`\b(?:` + strings.Join(majors, "|") + `)\.\d+\.\d+\b`)
	out, err := exec.Command("git", "-C", repoPath(), "ls-files", "*.md").Output()
	if err != nil {
		t.Fatal(err)
	}
	read := 0
	for _, file := range strings.Fields(string(out)) {
		if strings.HasPrefix(file, "docs/adrs/") {
			continue
		}
		body, err := os.ReadFile(repoPath(file))
		if err != nil {
			t.Fatal(err)
		}
		known := locked
		if file == pageOfChecks {
			known = checked
		}
		for _, named := range version.FindAllString(string(body), -1) {
			read++
			if !slices.Contains(known, named) {
				t.Errorf("%s names the engine %s, and those that it may name are %s", file, named, strings.Join(known, ", "))
			}
		}
	}
	if read == 0 {
		t.Error("no page names a version of an engine, so this proves nothing")
	}
}

// ofAMachine is the first column of a row whose name begins with a version.
var ofAMachine = regexp.MustCompile("(?m)^\\| `(\\d+\\.\\d+\\.\\d+-[^`]+)` \\|")

// TestThePageOfTheChecksHasEachMachine: whoever reads the name of a check looks for
// it there.
func TestThePageOfTheChecksHasEachMachine(t *testing.T) {
	page, err := os.ReadFile(repoPath(pageOfChecks))
	if err != nil {
		t.Fatal(err)
	}
	var rows, names []string
	for _, row := range ofAMachine.FindAllStringSubmatch(string(page), -1) {
		rows = append(rows, row[1])
	}
	for _, c := range cell.All {
		names = append(names, c.String())
	}
	if !slices.Equal(rows, names) {
		t.Errorf("%s has the machines\n\t%s\nand check/cell has\n\t%s", pageOfChecks, strings.Join(rows, "\n\t"), strings.Join(names, "\n\t"))
	}
}
