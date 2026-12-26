package consistency

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"
)

var shellAssignment = regexp.MustCompile(`(?m)^fixture='([^']+)'`)

// TestTheHarnessClearsTheFixtureTheSuitePulls: the pull path only exists
// while the image is absent.
//
// TestPullOnMissingImage proves that a container creation on an image the
// daemon does not have pulls it first. After one run the daemon has it
// cached, so the harness removes it before the suite starts and proves
// the removal. Remove something else — a stale tag, a digest that moved —
// and the removal succeeds, the fixture stays cached, and the test passes
// having exercised nothing.
//
// The two live in different languages and neither can see the other.
func TestTheHarnessClearsTheFixtureTheSuitePulls(t *testing.T) {
	const harnessPath = "test/contract/docker/remote-harness.sh"

	harness, err := os.ReadFile(repoPath(filepath.FromSlash(harnessPath)))
	if err != nil {
		t.Fatal(err)
	}
	match := shellAssignment.FindSubmatch(harness)
	if match == nil {
		t.Fatalf("%s assigns no fixture, so it clears nothing before the suite runs", harnessPath)
	}
	cleared := string(match[1])

	pulled := stringConst(t, filepath.Join("test", "contract", "docker", "contract_test.go"), "missingImage")
	if cleared != pulled {
		t.Errorf("%s clears %s; the suite pulls %s, which stays cached and turns "+
			"TestPullOnMissingImage into a no-op", harnessPath, cleared, pulled)
	}
}

// TestASuiteEndsBeforeItsJob: a suite that hangs names its test only when it
// ends by its own limit. When the limit of the job comes first the machine is
// gone, and nothing says what hung.
func TestASuiteEndsBeforeItsJob(t *testing.T) {
	harness := regexp.MustCompile(`\btest/\S+/remote-harness\.sh`)
	starts := regexp.MustCompile(`-test\.v\b.*`)
	own := regexp.MustCompile(`-test\.timeout=(\S+)`)
	suites := 0
	for file, one := range workflows(t) {
		for id, job := range one.Jobs {
			for _, step := range job.Steps {
				for _, script := range harness.FindAllString(step.Run, -1) {
					body, err := os.ReadFile(repoPath(filepath.FromSlash(script)))
					if err != nil {
						t.Fatal(err)
					}
					for _, call := range starts.FindAll(body, -1) {
						suites++
						limit := own.FindSubmatch(call)
						if limit == nil {
							t.Errorf("%s starts a suite with no -test.timeout: %s", script, call)
							continue
						}
						if of, err := time.ParseDuration(string(limit[1])); err != nil || of >= time.Duration(job.Minutes)*time.Minute {
							t.Errorf("%s gives a suite %s, and the job %s of %s has %d minutes: %v", script, limit[1], id, file, job.Minutes, err)
						}
					}
				}
			}
		}
	}
	if suites == 0 {
		t.Fatal("no job starts a suite, so this proves nothing")
	}
}

// stringConst is the value of a named string constant, read from the
// declaration rather than matched in the text: a constant is a value the
// compiler already knows, and the file is Go.
func stringConst(t *testing.T, file, name string) string {
	t.Helper()
	path := repoPath(filepath.FromSlash(file))
	parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", file, err)
	}
	for _, decl := range parsed.Decls {
		general, ok := decl.(*ast.GenDecl)
		if !ok || general.Tok != token.CONST {
			continue
		}
		for _, spec := range general.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok || len(value.Names) != 1 || len(value.Values) != 1 {
				continue
			}
			if value.Names[0].Name != name {
				continue
			}
			literal, ok := value.Values[0].(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				t.Fatalf("%s in %s is not a string literal", name, file)
			}
			unquoted, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Fatal(err)
			}
			return unquoted
		}
	}
	t.Fatalf("%s declares no constant %s, so this proves nothing", file, name)
	return ""
}
