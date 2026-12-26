package consistency

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
	"gopkg.in/yaml.v3"
)

// compiler matches a stage or a copy that brings a Go toolchain into an
// image. There is no Dockerfile parser in this module's graph and one
// name does not justify adding one; go.mod and the workflows are parsed
// rather than matched, because both have parsers here already.
var compiler = regexp.MustCompile(`(?m)^(?:FROM|COPY|RUN)\b.*\bgolang\b`)

// goClaim matches a text that names a patch release of Go: in prose, in the
// address of a badge, as a toolchain or as the tag of an image. A bare
// "Go 1.27" is the line and not the release.
var goClaim = regexp.MustCompile(`(?i)\bgo(?:lang)?[-: ]?[0-9]+\.[0-9]+\.[0-9]+`)

// goCommand matches a step that runs the go command, in its own folder or,
// with -C, in another.
var goCommand = regexp.MustCompile(`(?m)(?:^|[\s(])go (?:-C \S+ )?(?:build|env|install|list|mod|run|test|tool|vet)\b`)

// TestNoImageCompiles: a compiler of its own in an image is a second
// toolchain, which no test ran and which another updater moves. The
// programs are compiled before the images, by the Go of go.mod.
func TestNoImageCompiles(t *testing.T) {
	dockerfiles, err := filepath.Glob(repoPath("build", "*", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	if len(dockerfiles) == 0 {
		t.Fatal("no Dockerfile is here, so this proves nothing")
	}
	for _, dockerfile := range dockerfiles {
		body, err := os.ReadFile(dockerfile)
		if err != nil {
			t.Fatal(err)
		}
		if found := compiler.Find(body); found != nil {
			t.Errorf("%s brings a compiler of its own: %s", rel(dockerfile), found)
		}
	}
}

// TestGoIsNamedInGoModAlone: the release of Go that compiles the product
// is the `go` line of go.mod. An updater moves that line and sees no
// other, so a second place that names it either drifts or stops the
// update. The workflows give go.mod to actions/setup-go, which installs
// that release and stops the go command from fetching another.
func TestGoIsNamedInGoModAlone(t *testing.T) {
	product := module(t, "go.mod")
	if product.Go == nil || strings.Count(product.Go.Version, ".") != 2 {
		t.Errorf("the go line of go.mod names no exact release: %+v", product.Go)
	}
	// The go line of another module is the oldest that its dependencies
	// take, which an update of Go does not move.
	for _, file := range tracked(t, "go.mod", "**/go.mod") {
		if toolchain := module(t, file).Toolchain; toolchain != nil {
			t.Errorf("%s names Go again in its toolchain line: %s", file, toolchain.Name)
		}
	}

	installs := 0
	for _, file := range tracked(t, "*.yml", "*.yaml") {
		for _, document := range documents(t, file) {
			for _, key := range []string{"GOTOOLCHAIN", "go-version"} {
				for _, got := range valuesOf(document, key) {
					t.Errorf("%s names Go again: %s: %s", file, key, got)
				}
			}
			for _, got := range valuesOf(document, "go-version-file") {
				installs++
				if got != "go.mod" {
					t.Errorf("%s installs the Go of %s; want that of go.mod", file, got)
				}
			}
		}
	}
	if installs == 0 {
		t.Fatal("no workflow installs Go, so this proves nothing")
	}

	for _, file := range tracked(t) {
		// The module files are read above, go.sum follows them, and an entry
		// of the changelog is about a release that has been.
		if name := path.Base(file); name == "go.mod" || name == "go.sum" || file == "CHANGELOG.md" {
			continue
		}
		body, err := os.ReadFile(repoPath(file))
		if err != nil {
			t.Fatal(err)
		}
		for number, line := range strings.Split(string(body), "\n") {
			if claim := goClaim.FindString(line); claim != "" {
				t.Errorf("%s:%d names %s; go.mod is the place that does", file, number+1, claim)
			}
		}
	}
}

// TestEveryJobThatRunsGoInstallsTheGoOfGoMod: the go line is the lowest
// release that may compile, and not the one that does. A job that installs
// no Go, or that gives actions/setup-go no version, compiles with the one of
// its machine, and a newer one than go.mod names is taken without a word. The
// tree comes first, since it holds go.mod and each program that a step runs.
func TestEveryJobThatRunsGoInstallsTheGoOfGoMod(t *testing.T) {
	checked := 0
	for file, one := range workflows(t) {
		for name, job := range one.Jobs {
			tree, installed := false, false
			for _, step := range job.Steps {
				tree = tree || strings.HasPrefix(step.Uses, "actions/checkout@")
				installed = installed || tree && strings.HasPrefix(step.Uses, "actions/setup-go@") &&
					step.With["go-version-file"] == "go.mod"
				if !goCommand.MatchString(step.Run) {
					continue
				}
				checked++
				if !installed {
					t.Errorf("%s: job %s runs go before it has the tree and the Go of go.mod", file, name)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no job runs go, so this proves nothing")
	}
}

// TestTheProductDeclaresNoToolOfAnother: a program that only checks the code
// would bring its dependencies to the module that ships, where an update of a
// linter reads as one of the product, and so does an alert. The programs of
// this tree bring nothing: test/architecture holds what they link.
func TestTheProductDeclaresNoToolOfAnother(t *testing.T) {
	product := module(t, "go.mod")
	for _, tool := range product.Tool {
		if !strings.HasPrefix(tool.Path, product.Module.Mod.Path+"/") {
			t.Errorf("go.mod declares the tool %s; its place is a module below tools/", tool.Path)
		}
	}
	if len(module(t, "tools/go.mod").Tool) == 0 {
		t.Error("tools/go.mod declares no tool, so this proves nothing")
	}
}

// TestDependabotReadsEveryModule: an entry of Dependabot reads one
// directory and none below it, so a module that has no entry keeps its
// versions and nothing says so. A list of packages of Python is one too.
func TestDependabotReadsEveryModule(t *testing.T) {
	body, err := os.ReadFile(repoPath(".github", "dependabot.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Updates []struct {
			Ecosystem string `yaml:"package-ecosystem"`
			Directory string `yaml:"directory"`
		} `yaml:"updates"`
	}
	if err := yaml.Unmarshal(body, &config); err != nil {
		t.Fatalf("parse dependabot.yml: %v", err)
	}
	read := map[string]bool{}
	for _, update := range config.Updates {
		read[update.Ecosystem+" "+update.Directory] = true
	}
	ecosystems := map[string]string{"go.mod": "gomod", "requirements.txt": "pip"}
	for _, file := range tracked(t, "go.mod", "**/go.mod", "**/requirements.txt") {
		ecosystem := ecosystems[path.Base(file)]
		if directory := path.Join("/", path.Dir(file)); !read[ecosystem+" "+directory] {
			t.Errorf("dependabot.yml has no %s entry for %s, the directory of %s", ecosystem, directory, file)
		}
	}
}

// module reads a go.mod.
func module(t *testing.T, file string) *modfile.File {
	t.Helper()
	body, err := os.ReadFile(repoPath(file))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := modfile.Parse(file, body, nil)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

// documents reads every document of a YAML file. Unmarshal into a Node
// decodes the first and returns no error for whatever follows a `---`,
// so a version in a later one would never be read. A file that cannot be
// parsed is reported and not skipped.
func documents(t *testing.T, file string) []*yaml.Node {
	t.Helper()
	body, err := os.ReadFile(repoPath(file))
	if err != nil {
		t.Fatal(err)
	}
	var found []*yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(body))
	for {
		document := new(yaml.Node)
		err := decoder.Decode(document)
		if errors.Is(err, io.EOF) {
			return found
		}
		if err != nil {
			t.Errorf("parse %s: %v", file, err)
			return found
		}
		found = append(found, document)
	}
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
