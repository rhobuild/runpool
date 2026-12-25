package consistency

import (
	"bytes"
	"errors"
	"go/version"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
	"gopkg.in/yaml.v3"
)

// builderStage matches the Go builder a Dockerfile builds from. There is
// no Dockerfile parser in this module's graph and one line of a stable
// format does not justify adding one; go.mod and the workflows are
// parsed rather than matched, because both have parsers here already.
var builderStage = regexp.MustCompile(`(?m)^FROM (?:--platform=\S+ )?golang:([0-9][^-@ ]*)`)

// goClaim matches a document naming a complete Go patch version, in
// prose or inside a badge URL. A bare "Go 1.26" is a language version
// and not a claim about the toolchain, so it is not matched.
var goClaim = regexp.MustCompile(`(?:Go[- ])([0-9]+\.[0-9]+\.[0-9]+)`)

// TestEveryBuilderAndGateNamesTheGoThatGoModDeclares: an image tag, a
// workflow variable and a module directive are three ecosystems, and
// every updater sees one of them.
//
// They drift silently and the drift is invisible in a green build: the
// binary an image ships would be compiled by a toolchain no test ever
// ran, which is the one thing a reproducible build is supposed to rule
// out. The workflow half is the same argument one step earlier — a gate
// that resolves its own compiler proves something about a toolchain the
// release may never use.
//
// This replaces a shell check that read all three with sed. Dependabot
// is configured to propose only patch bumps for the builder, so this is
// the check behind that policy rather than a substitute for it.
func TestEveryBuilderAndGateNamesTheGoThatGoModDeclares(t *testing.T) {
	want := declaredToolchain(t)

	builders, err := filepath.Glob(repoPath("build", "*", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	if len(builders) == 0 {
		t.Fatal("no Dockerfile builds anything, so this proves nothing")
	}
	for _, dockerfile := range builders {
		body, err := os.ReadFile(dockerfile)
		if err != nil {
			t.Fatal(err)
		}
		found := builderStage.FindAllStringSubmatch(string(body), -1)
		if len(found) == 0 {
			t.Errorf("%s has no golang builder stage", rel(dockerfile))
			continue
		}
		for _, match := range found {
			if match[1] != want {
				t.Errorf("%s builds with golang:%s; go.mod declares %s",
					rel(dockerfile), match[1], want)
			}
		}
	}

	workflows, err := filepath.Glob(repoPath(".github", "workflows", "*.y*ml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(workflows) == 0 {
		t.Fatal("no workflow runs anything, so this proves nothing")
	}
	for _, workflow := range workflows {
		body, err := os.ReadFile(workflow)
		if err != nil {
			t.Fatal(err)
		}
		var document yaml.Node
		if err := yaml.Unmarshal(body, &document); err != nil {
			t.Errorf("parse %s: %v", rel(workflow), err)
			continue
		}
		// Every level, not the workflow's own: a job or a step may set
		// its own, and the one that disagrees is the drift this exists
		// to find.
		pinned := valuesOf(&document, "GOTOOLCHAIN")
		if len(pinned) == 0 {
			t.Errorf("%s pins no GOTOOLCHAIN, so its steps may resolve another compiler",
				rel(workflow))
			continue
		}
		for _, got := range pinned {
			if got != "go"+want {
				t.Errorf("%s pins GOTOOLCHAIN %s; go.mod declares %s", rel(workflow), got, want)
			}
		}
	}

	// The fourth ecosystem is prose, and nothing above reads it: the
	// landing page's badge, the prerequisite line beneath it and the
	// contributing guide each name a version, and the guide names go.mod
	// while doing it. A contributor installs what the page tells them to
	// and meets a toolchain error the page cannot explain.
	//
	// Prose states the requirement, not the toolchain: a reader wants to
	// know whether the Go they have will build this, and the answer is
	// the `go` directive.
	minimum := declaredGo(t)
	told := 0
	for _, file := range tracked(t, "*.md") {
		body, err := os.ReadFile(repoPath(file))
		if err != nil {
			t.Fatal(err)
		}
		for number, line := range strings.Split(string(body), "\n") {
			for _, match := range goClaim.FindAllStringSubmatch(line, -1) {
				told++
				if match[1] != minimum {
					t.Errorf("%s:%d names Go %s; go.mod requires %s",
						file, number+1, match[1], minimum)
				}
			}
		}
	}
	if told == 0 {
		t.Fatal("no document names a Go version, so this proves nothing")
	}

	// A `go-version:` scalar is a toolchain chosen by hand, wherever it
	// is: the workflows here all say `go-version-file: go.mod` and are
	// covered above, but the end-to-end fixture pins a version literally,
	// and nothing above reads it.
	//
	// A file this cannot parse is reported rather than skipped. The one
	// file the arm exists for is the fixture, and a silent skip would
	// remove exactly it the first time a stray tab or a templating
	// expression made it unparseable.
	for _, file := range tracked(t, "*.yml", "*.yaml") {
		body, err := os.ReadFile(repoPath(file))
		if err != nil {
			t.Fatal(err)
		}
		// Every document. Unmarshal into a Node decodes the first and
		// returns no error for whatever follows a `---`, so a version
		// pinned in a later one would never be read.
		decoder := yaml.NewDecoder(bytes.NewReader(body))
		for {
			var document yaml.Node
			err := decoder.Decode(&document)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Errorf("parse %s: %v", file, err)
				break
			}
			for _, got := range valuesOf(&document, "go-version") {
				if got != want {
					t.Errorf("%s pins go-version %s; go.mod declares %s", file, got, want)
				}
			}
		}
	}
}

// TestTheModuleAsksForTheReleaseLineItIsBuiltWith: the `go` directive of
// a main module also chooses the defaults its programs run with. Built
// by Go 1.27 under `go 1.26.0`, a program keeps the behaviours of 1.26
// that 1.27 changed, so a release would name one Go and behave as
// another. The two directives move together, and the oldest patch
// release of the line is enough to build.
func TestTheModuleAsksForTheReleaseLineItIsBuiltWith(t *testing.T) {
	toolchain := declaredToolchain(t)
	want := strings.TrimPrefix(version.Lang("go"+toolchain), "go") + ".0"
	if got := declaredGo(t); got != want {
		t.Errorf("go.mod asks for Go %s and builds with %s, which runs with the defaults of %s; want %s",
			got, toolchain, got, want)
	}
}

// declaredGo is the lowest Go a build of this module may use: the `go`
// directive, which is the first patch release of the toolchain's line.
//
// It is not the toolchain the gates run. Fusing the two published our
// own desk as a requirement, refusing anyone whose patch release
// differed from ours for no reason the code could name.
func declaredGo(t *testing.T) string {
	t.Helper()
	path := repoPath("go.mod")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := modfile.Parse(path, body, nil)
	if err != nil {
		t.Fatalf("parse go.mod: %v", err)
	}
	if parsed.Go == nil || parsed.Go.Version == "" {
		t.Fatal("go.mod declares no Go version")
	}
	return parsed.Go.Version
}

// declaredToolchain is the toolchain go.mod names, without its "go"
// prefix: the one the builders, the gates and the release compile with.
// Without a `toolchain` directive it is the `go` directive's: at the
// first release of a line the two are equal, and `go mod tidy` drops
// the one that repeats the other.
func declaredToolchain(t *testing.T) string {
	t.Helper()
	path := repoPath("go.mod")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := modfile.Parse(path, body, nil)
	if err != nil {
		t.Fatalf("parse go.mod: %v", err)
	}
	if parsed.Toolchain == nil {
		return declaredGo(t)
	}
	return strings.TrimPrefix(parsed.Toolchain.Name, "go")
}

// valuesOf collects every scalar a mapping key holds anywhere in a
// document, at any depth.
func valuesOf(node *yaml.Node, key string) []string {
	var found []string
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value != key {
				continue
			}
			// A sequence is how a matrix names several, and reading
			// only scalars would pass every one of them.
			switch value := node.Content[i+1]; value.Kind {
			case yaml.ScalarNode:
				found = append(found, value.Value)
			case yaml.SequenceNode:
				for _, item := range value.Content {
					if item.Kind == yaml.ScalarNode {
						found = append(found, item.Value)
					}
				}
			}
		}
	}
	for _, child := range node.Content {
		found = append(found, valuesOf(child, key)...)
	}
	return found
}

func rel(path string) string {
	return strings.TrimPrefix(filepath.ToSlash(path), "../../")
}
