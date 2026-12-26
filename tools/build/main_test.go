package main

import (
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const capsule = "example.com/capsule@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// TestAProgramStatesTheTagThatItWasBuiltFrom builds this tree under a tag
// of its own, in a clone with no more history than the one that GitHub's
// runner makes, and asks the program what it is.
func TestAProgramStatesTheTagThatItWasBuiltFrom(t *testing.T) {
	if testing.Short() {
		t.Skip("it compiles the programs twice")
	}
	const tag = "v2.0.0-rc.1"
	root := cloneAt(t, tag)

	if err := build(t.Context(), root, "linux", ""); err == nil {
		t.Error("a platform with no architecture is accepted")
	}

	program := buildHere(t, root)
	var says struct {
		Version, Commit, Go string
		CommitTime          string `json:"commit_time"`
		Dirty               bool
		CapsuleImage        string `json:"capsule_image"`
	}
	out, err := exec.Command(program, "version", "--json").Output()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out, &says); err != nil {
		t.Fatalf("%v in %s", err, out)
	}
	if says.Version != tag || says.Dirty {
		t.Errorf("the program is %s (changed: %t); want %s", says.Version, says.Dirty, tag)
	}
	if want := git(t, root, "rev-parse", "HEAD"); says.Commit != want {
		t.Errorf("the program is of commit %s; want %s", says.Commit, want)
	}
	if want := "2027-01-04T12:00:00Z"; says.CommitTime != want {
		t.Errorf("the commit is of %s; want %s", says.CommitTime, want)
	}
	if says.CapsuleImage != capsule {
		t.Errorf("the program launches %s; want %s", says.CapsuleImage, capsule)
	}
	if says.Go != runtime.Version() {
		t.Errorf("the program was compiled by %s; the tests run on %s", says.Go, runtime.Version())
	}
	if out, err := exec.Command(program, "version", "--check-release="+tag).CombinedOutput(); err != nil {
		t.Errorf("the release is refused: %v\n%s", err, out)
	}

	// A file that git does not know is enough: it may be a source that
	// the program was compiled with.
	if err := os.WriteFile(filepath.Join(root, "stray.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	program = buildHere(t, root)
	out, err = exec.Command(program, "version", "--json").Output()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out, &says); err != nil || !says.Dirty {
		t.Errorf("a program of a changed tree does not say so: %v\n%s", err, out)
	}
	out, err = exec.Command(program, "version", "--check-release="+tag).CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || !strings.Contains(string(out), tag+"+dirty") {
		t.Errorf("a program of a changed tree passes for the release: %v\n%s", err, out)
	}

	// Left to itself, Go leaves the history out where git is missing.
	goroot, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(strings.TrimSpace(string(goroot)), "bin"))
	if err := build(t.Context(), root, runtime.GOOS+"/"+runtime.GOARCH, capsule); err == nil {
		t.Error("a program is built with no version where git is missing")
	}
}

// TestTheSettingsOfAPersonEnterNoProgram: what he compiles is what anybody else does.
func TestTheSettingsOfAPersonEnterNoProgram(t *testing.T) {
	if testing.Short() {
		t.Skip("it compiles the programs")
	}
	root, other := cloneAt(t, "v2.0.0-rc.1"), t.TempDir()
	workspace := filepath.Join(other, "go.work")
	if err := errors.Join(
		os.WriteFile(filepath.Join(other, "go.mod"), []byte("module example.test/other\n\ngo 1.25\n"), 0o600),
		os.WriteFile(workspace, []byte("go "+strings.TrimPrefix(runtime.Version(), "go")+"\n\nuse (\n\t.\n\t"+filepath.ToSlash(root)+"\n)\n"), 0o600),
	); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOWORK", workspace)
	t.Setenv("GOAMD64", "v3")
	t.Setenv("GOFLAGS", "-tags=netgo")
	t.Setenv("GOFIPS140", "latest")
	t.Setenv("GOEXPERIMENT", "nojsonv2")
	if err := build(t.Context(), root, "linux/amd64", ""); err != nil {
		t.Fatal(err)
	}
	info, err := buildinfo.ReadFile(filepath.Join(root, "dist", "linux", "amd64", "runpool-helper"))
	if err != nil {
		t.Fatal(err)
	}
	for _, setting := range info.Settings {
		if slices.Contains([]string{"-tags", "GOFIPS140", "GOEXPERIMENT"}, setting.Key) || setting.Key == "GOAMD64" && setting.Value != "v1" {
			t.Errorf("the program has %s=%s", setting.Key, setting.Value)
		}
	}
}

// TestTheGoOfAProgramIsTheOneOfGoMod: a newer one of this computer compiles other bytes.
func TestTheGoOfAProgramIsTheOneOfGoMod(t *testing.T) {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "go.mod"), []byte("module example.test/a\n\ngo 1.25.3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := exact(t.Context(), folder); err != nil || !slices.Contains(got, "GOTOOLCHAIN=go1.25.3") {
		t.Errorf("it is compiled with %q, %v", got, err)
	}
}

// TestAWordThatIsNoFlagIsRefused: a platform with no -platform before it
// would leave the build to the default one.
func TestAWordThatIsNoFlagIsRefused(t *testing.T) {
	for _, words := range [][]string{{"linux/riscv64"}, {"iptables", "arm64"}, {"sources", "here.tar.gz"}, {"image", "here.tar"}} {
		out, err := exec.Command("go", append([]string{"run", "."}, words...)...).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "unexpected argument") {
			t.Errorf("go run ./tools/build %s: %v\n%s", strings.Join(words, " "), err, out)
		}
	}
}

func TestTheHelperIsBuiltForLinuxAlone(t *testing.T) {
	const controller, supervisor, helper = "./cmd/runpool", "./cmd/capsule-supervisor", "./cmd/runpool-helper"
	for goos, want := range map[string][]string{
		"linux":  {controller, supervisor, helper},
		"darwin": {controller, supervisor},
	} {
		if got := packages(goos); !slices.Equal(got, want) {
			t.Errorf("for %s it builds %q, and not %q", goos, got, want)
		}
	}
}

// buildHere compiles the tree in root for this machine and gives the path
// of the controller.
func buildHere(t *testing.T, root string) string {
	t.Helper()
	if err := build(t.Context(), root, runtime.GOOS+"/"+runtime.GOARCH, capsule); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "dist", runtime.GOOS, runtime.GOARCH)
	for _, name := range packages(runtime.GOOS) {
		if _, err := os.Stat(filepath.Join(out, filepath.Base(name))); err != nil {
			t.Error(err)
		}
	}
	return filepath.Join(out, "runpool")
}

// cloneAt commits the files of this repository under a tag, and gives a
// clone that holds that commit and nothing before it.
func cloneAt(t *testing.T, tag string) string {
	t.Helper()
	origin := t.TempDir()
	copyTree(t, origin)
	git(t, origin, "init", "--quiet")
	git(t, origin, "add", "--all")
	git(t, origin, "commit", "--quiet", "--message", "a release")
	git(t, origin, "tag", tag)
	root := filepath.Join(t.TempDir(), "clone")
	git(t, origin, "clone", "--quiet", "--depth", "1", "--branch", tag, "file://"+origin, root)
	return root
}

// copyTree copies the files of this tree as they are now, also one that
// git does not track yet: another may need it.
func copyTree(t *testing.T, into string) {
	t.Helper()
	for _, name := range strings.Split(git(t, "../..", "ls-files", "-coz", "--exclude-standard"), "\x00") {
		if name == "" {
			continue
		}
		from, err := os.Open(filepath.Join("../..", name))
		if errors.Is(err, os.ErrNotExist) {
			continue // deleted here and not yet committed
		}
		if err != nil {
			t.Fatal(err)
		}
		defer from.Close()
		path := filepath.Join(into, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		to, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(to, from)
		if err := errors.Join(err, to.Close()); err != nil {
			t.Fatal(err)
		}
	}
}

// git runs git with none of the settings of whoever runs the test, and as
// an author and a date that do not change.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_AUTHOR_DATE=2027-01-04T12:00:00Z",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com", "GIT_COMMITTER_DATE=2027-01-04T12:00:00Z")
	out, err := command.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			t.Fatalf("git %s: %v\n%s", args[0], err, exit.Stderr)
		}
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}
