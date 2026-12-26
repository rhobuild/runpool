// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package consistency

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// release is a published version, with how many forms its program has and the
// digest of them all.
type release struct {
	version string
	forms   int
	digest  string
}

// published has each release whose store is in state.db. A line is added with
// the section of the release in the changelog, and never changed.
var published []release

// ofState finds the releases in the changelog, which each tag needs. Those of 1.x
// have a store of another kind.
var ofState = regexp.MustCompile(`(?m)^## (v(\d+)\.\S+)`)

// TestAPublishedFormKeepsItsBytes: a store says which form it has by a number, so
// one that a release made is read wrongly by a program where that number is of
// other tables.
func TestAPublishedFormKeepsItsBytes(t *testing.T) {
	changelog, err := os.ReadFile(repoPath("CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(repoPath("internal", "state", "forms", "*.sql"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("the store has the forms %v, %v", paths, err)
	}
	var forms []string // Glob gives them in the order of their numbers
	for _, path := range paths {
		form, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		forms = append(forms, string(form))
	}
	for _, wrong := range changed(string(changelog), forms, published) {
		t.Error(wrong)
	}
}

// changed tells which releases have forms that nobody holds, or that are no
// longer what they were.
func changed(changelog string, forms []string, held []release) (all []string) {
	digest := func(count int) string {
		return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(forms[:count], "\x00"))))
	}
	for _, named := range ofState.FindAllStringSubmatch(changelog, -1) {
		major, err := strconv.Atoi(named[2])
		if err != nil || major >= 2 && !slices.ContainsFunc(held, func(r release) bool { return r.version == named[1] }) {
			all = append(all, fmt.Sprintf("the changelog has %s, and nothing holds its forms: add {%q, %d, %q} to published",
				named[1], named[1], len(forms), digest(len(forms))))
		}
	}
	for _, r := range held {
		if r.forms > len(forms) || digest(r.forms) != r.digest {
			all = append(all, fmt.Sprintf("the first forms, up to %06d.sql, are not those of %s: put them back, and write the change as a form after the last",
				r.forms, r.version))
		}
	}
	return all
}

func TestWhichFormsMayChange(t *testing.T) {
	const former, first = "# Changelog\n\n## v1.3.0 — 2026-09-02\n", "## v2.0.0-rc.1 — 2027-01-09\n"
	one := release{"v2.0.0-rc.1", 1, fmt.Sprintf("%x", sha256.Sum256([]byte("one")))}
	for _, test := range []struct {
		name, changelog string
		forms           []string
		held            []release
		want            string
	}{
		{"before the first release", former, []string{"any"}, nil, ""},
		{"while it is written", former + "## Unreleased\n", []string{"any"}, nil, ""},
		{"a release that nobody holds", first + former, []string{"one"}, nil,
			"the changelog has v2.0.0-rc.1, and nothing holds its forms: add " + fmt.Sprintf("{%q, 1, %q}", one.version, one.digest) + " to published"},
		{"the same", first + former, []string{"one"}, []release{one}, ""},
		{"a form after it", first + former, []string{"one", "two"}, []release{one}, ""},
		{"another text", first + former, []string{"one more"}, []release{one}, "the first forms, up to 000001.sql, are not those of v2.0.0-rc.1"},
		{"a form that left", first + former, nil, []release{one}, "the first forms, up to 000001.sql, are not those of v2.0.0-rc.1"},
		{"a later release", "## v2.1.0\n" + first + former, []string{"one", "two"}, []release{one}, "the changelog has v2.1.0, and nothing holds its forms: add"},
		{"one of a later major version", "## v10.0.0\n" + first, []string{"one"}, []release{one}, "the changelog has v10.0.0, and nothing holds its forms: add"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := changed(test.changelog, test.forms, test.held)
			if test.want == "" && len(got) > 0 || test.want != "" && (len(got) != 1 || !strings.HasPrefix(got[0], test.want)) {
				t.Errorf("it told %q; want %q", got, test.want)
			}
		})
	}
}
