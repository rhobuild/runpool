package consistency

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	relativeLink   = regexp.MustCompile(`\]\(([^)]+)\)`)
	pathShaped     = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	versionHeading = regexp.MustCompile(`(?m)^## v`)
)

// TestEveryPathTheDocumentationNamesResolves: a rename is only safe if
// something notices the references it leaves behind.
//
// Two forms name a file and only one of them is a link. The shell check
// this replaces read `](target)` and nothing else, so it covered two of
// the documentation's references to scripts and missed every path
// written as prose or as a command — the gate commands in
// CONTRIBUTING.md, the drill invocation in the runbook, the contract
// script in an ADR. Those are the references a rename actually breaks,
// because a link is at least visibly broken on the rendered page while a
// stale path reads as fact.
//
// Markdown structure is not parsed and code blocks are not skipped, on
// purpose: a path inside a fenced example is a path somebody will copy,
// and staleness there is worse rather than exempt. What keeps that from
// flagging prose is the definition of a path claim below, not the
// document's syntax.
//
// History is not a claim about this tree: the changelog's section of an
// earlier version, or a record that another one amends, names what was here
// then. Its links are still held, since a link has to open: one to a file
// that left names the tag that has it.
//
// It is deliberately offline: external URLs are not fetched, which would
// make the gate flaky and slow. Only the in-repo references a
// reorganization can silently break.
func TestEveryPathTheDocumentationNamesResolves(t *testing.T) {
	// A token is a claim about this repository when its first segment
	// names something at the root. Without that test the check reads
	// `linux/amd64`, `modernc.org/sqlite` and `actions/cache` as paths:
	// measured across the documentation, one token in three that holds a
	// slash is not a path here at all. What git ignores is not at the
	// root in this sense: a build leaves dist/, and a page may say what
	// a command writes there.
	topLevel := map[string]bool{}
	for _, file := range tracked(t, "*") {
		root, _, _ := strings.Cut(file, "/")
		topLevel[root] = true
	}

	links, paths := 0, 0
	for _, file := range tracked(t, "*.md") {
		body, err := os.ReadFile(repoPath(file))
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Dir(file)
		history := historyFrom(file, string(body))
		for number, line := range strings.Split(string(body), "\n") {
			for _, match := range relativeLink.FindAllStringSubmatch(line, -1) {
				target := linkTarget(match[1])
				if target == "" {
					continue
				}
				links++
				if _, err := os.Stat(repoPath(filepath.Join(dir, target))); err != nil {
					t.Error(unresolved(file, number, match[1], "link"))
				}
			}
			if number >= history {
				continue
			}
			for _, token := range strings.Fields(line) {
				target := pathClaim(token, topLevel)
				if target == "" {
					continue
				}
				paths++
				if _, err := os.Stat(repoPath(target)); err != nil {
					t.Error(unresolved(file, number, target, "path"))
				}
			}
		}
	}
	if links == 0 || paths == 0 {
		t.Fatalf("the documentation holds %d links and %d paths of this repository, so this proves nothing", links, paths)
	}
}

// historyFrom is the line, counted from zero, where a document begins to tell
// what was true before and no longer has to be. For most it is past the end.
func historyFrom(file, body string) int {
	if file == "CHANGELOG.md" {
		if versions := versionHeading.FindAllStringIndex(body, 2); len(versions) == 2 {
			return strings.Count(body[:versions[1][0]], "\n")
		}
	}
	if status := adrStatusLine.FindStringSubmatch(body); status != nil && filepath.Dir(file) == "docs/adrs" {
		if status[1] == "amended" || status[1] == "superseded" {
			return 0
		}
	}
	return strings.Count(body, "\n") + 1
}

// TestOnlyHistoryMayNameWhatLeft: the paths of the newest version and of a
// decision that stands are held, or the exemption would take in the text that
// a rename breaks.
func TestOnlyHistoryMayNameWhatLeft(t *testing.T) {
	const changelog = "# Changelog\n\n## v2.0.0 — 2027-01-02\n\nNew.\n\n## v1.3.0 — 2026-09-02\n\nOld.\n"
	for name, c := range map[string]struct {
		file, body string
		want       int
	}{
		"the changelog, from its second version": {"CHANGELOG.md", changelog, 6},
		"a changelog with one version":           {"CHANGELOG.md", "# Changelog\n\n## v2.0.0\n", 4},
		"another page with the same headings":    {"docs/runbook.md", changelog, 10},
		"another page that declares a status":    {"docs/runbook.md", "# A\n\n**Status:** amended\n", 4},
		"a decision that stands":                 {"docs/adrs/a.md", "# A\n\n**Status:** implemented\n", 4},
		"one that was amended":                   {"docs/adrs/a.md", "# A\n\n**Status:** amended\n", 0},
		"one that was superseded":                {"docs/adrs/a.md", "# A\n\n**Status:** superseded\n", 0},
	} {
		if got := historyFrom(c.file, c.body); got != c.want {
			t.Errorf("%s: history begins at line %d; want %d", name, got, c.want)
		}
	}
}

func unresolved(file string, number int, target, kind string) string {
	return fmt.Sprintf("%s:%d names %s as a %s, and nothing is there",
		file, number+1, target, kind)
}

// linkTarget is the in-repo path a markdown link names, or empty for one
// this check does not follow. A link with a #fragment is checked up to
// the fragment; a bare #fragment is a same-file anchor.
func linkTarget(target string) string {
	target = strings.SplitN(target, "#", 2)[0]
	target = strings.SplitN(target, " ", 2)[0]
	switch {
	case target == "",
		strings.HasPrefix(target, "http://"),
		strings.HasPrefix(target, "https://"),
		strings.HasPrefix(target, "mailto:"):
		return ""
	}
	return target
}

// pathClaim is the repository path a token names, or empty when it is
// something else: a module path, a platform, a container path, a URL, a
// configuration key.
func pathClaim(token string, topLevel map[string]bool) string {
	// A sentence ends with a full stop, and the name of a hidden folder
	// begins with one.
	const marks = "`*_\"',;:!?()[]{}<>"
	// A command gives a path to an option, or puts the name of this repository
	// before it.
	token = token[strings.LastIndex(token, "=")+1:]
	token = strings.TrimRight(strings.TrimLeft(token, marks), marks+".")
	token = strings.TrimPrefix(token, "rhobuild/runpool/")
	token = strings.TrimPrefix(token, "./")
	token = strings.SplitN(token, "#", 2)[0]
	token = strings.TrimRight(token, "/")
	switch {
	case !strings.Contains(token, "/"),
		strings.Contains(token, "://"),
		strings.HasPrefix(token, "/"),
		!pathShaped.MatchString(token):
		return ""
	}
	if !topLevel[strings.SplitN(token, "/", 2)[0]] {
		return ""
	}
	return token
}

// TestAPathIsReadWholeFromAWord: a word that is not taken for a path is
// never looked for, so the page that names it passes though it is gone.
func TestAPathIsReadWholeFromAWord(t *testing.T) {
	topLevel := map[string]bool{".github": true, "scripts": true}
	for token, want := range map[string]string{
		"`.github/workflows/gone.yml`":                ".github/workflows/gone.yml",
		"(`.github/workflows/gone.yml`),":             ".github/workflows/gone.yml",
		"scripts/ci/gone.sh.":                         "scripts/ci/gone.sh",
		"**`./scripts/ci/gone.sh`**":                  "scripts/ci/gone.sh",
		"scripts/ci/":                                 "scripts/ci",
		"scripts/ci/gone.sh#usage":                    "scripts/ci/gone.sh",
		"-modfile=scripts/gone.mod`,":                 "scripts/gone.mod",
		"rhobuild/runpool/.github/workflows/gone.yml": ".github/workflows/gone.yml",
		"github/codeql-action":                        "",
		"linux/amd64":                                 "",
		"/scripts/ci":                                 "",
		"../scripts/ci":                               "",
		"https://example.com/scripts/ci.sh":           "",
		".github":                                     "",
	} {
		if got := pathClaim(token, topLevel); got != want {
			t.Errorf("%s names %q; want %q", token, got, want)
		}
	}
}

// tracked is every file git knows about matching the patterns, including
// ones not yet added: a reference is worth checking from the moment it is
// written.
func tracked(t *testing.T, patterns ...string) []string {
	t.Helper()
	args := append([]string{"-C", repoPath(), "ls-files", "-co",
		"--exclude-standard", "--"}, patterns...)
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	var files []string
	for _, file := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if file != "" {
			files = append(files, file)
		}
	}
	if len(files) < 2 {
		t.Fatalf("the tree holds %d files matching %v, so this proves nothing",
			len(files), patterns)
	}
	return files
}
