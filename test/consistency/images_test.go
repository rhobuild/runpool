package consistency

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

var (
	// anyBase is a line that brings an image in: FROM, in any case, or the
	// from= of a COPY or of a mount, which in a file of one stage can only
	// name another image.
	anyBase = regexp.MustCompile(`(?mi)^[ \t]*(?:from[ \t].*|(?:[^#\s].*)?\bfrom=.*)$`)
	// pinnedBase is a base named whole on its line: the tag that a bot
	// updates, and the digest that the build takes.
	pinnedBase = regexp.MustCompile(`^FROM [a-z0-9./-]+:[A-Za-z0-9._-]+@sha256:[0-9a-f]{64}$`)
)

// TestEachImageIsBuiltFromOnePinnedBase. A tag alone can move, and would put
// bytes that nobody reviewed inside a privileged container. A second base
// would be a second version to keep in step with the first by hand: the
// Docker engine of a capsule is the one that GitHub released with the runner.
//
// scripts/qualification/start-jit-runner.sh reads this line too, to start the
// runner that the capsule is built from, and so do the workflows, to pull the
// base before a build.
func TestEachImageIsBuiltFromOnePinnedBase(t *testing.T) {
	files, err := filepath.Glob(repoPath("build", "*", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("found %d Dockerfiles under build/, and the release publishes two images", len(files))
	}
	for _, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		bases := anyBase.FindAllString(string(body), -1)
		if len(bases) != 1 {
			t.Errorf("%s has %d bases, %q; want one", file, len(bases), bases)
			continue
		}
		if !pinnedBase.MatchString(bases[0]) {
			t.Errorf("%s: %q does not name its base as name:tag@sha256:digest", file, bases[0])
		}
	}
}
