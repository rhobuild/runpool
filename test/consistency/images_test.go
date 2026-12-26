package consistency

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
	// ofRegistry is an image with its registry, up to its tag or its digest, which
	// a program may put after it. One with no registry is of Docker Hub.
	ofRegistry = regexp.MustCompile(`(?m)(?:^|[\s"'=]|docker://)(((?:[a-z0-9-]+\.)+[a-z]+(?::[0-9]+)?)/[a-z0-9./_-]*[a-z0-9])(?::["A-Za-z0-9]|@sha256:)`)
	// ofNobody is a name that stands for a registry in a test and is of none.
	ofNobody = regexp.MustCompile(`(?:^example\.com|\.example|\.test)$`)
)

// TestEachImageIsBuiltFromOnePinnedBase. A tag alone can move, and would put
// bytes that nobody reviewed inside a privileged container. A second base
// would be a second version to keep in step with the first by hand: the
// Docker engine of a capsule is the one that GitHub released with the runner.
//
// scripts/qualification/start-jit-runner.sh reads this line too, to start the
// runner that the capsule is built from, and so do the workflows and
// `go tool check images`, to pull the base before a build.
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

// imagesOf counts the images that a text names with their registry, and gives
// those whose registry is none of the three that serve the machines of GitHub.
func imagesOf(text string) (found int, refused []string) {
	for _, image := range ofRegistry.FindAllStringSubmatch(text, -1) {
		if ofNobody.MatchString(image[2]) {
			continue
		}
		found++
		if !slices.Contains([]string{"docker.io", "gcr.io", "ghcr.io"}, image[2]) {
			refused = append(refused, image[1])
		}
	}
	return found, refused
}

// TestEachImageComesFromARegistryThatServesGitHubsMachines. A registry may limit
// what one address takes with no login, and the machines of GitHub share theirs
// with everybody: public.ecr.aws refused them an image for its limit of data.
// Docker Hub sets them no limit for its public images, and the pages of the other
// two name none that holds by default. Another enters after its page is read.
func TestEachImageComesFromARegistryThatServesGitHubsMachines(t *testing.T) {
	all := 0
	for _, file := range tracked(t, "*.go", "*.sh", "*Dockerfile", "*.yml", "*.yaml") {
		body, err := os.ReadFile(repoPath(file))
		if err != nil {
			t.Fatal(err)
		}
		found, refused := imagesOf(string(body))
		all += found
		for _, image := range refused {
			t.Errorf("%s takes %s, whose registry may refuse the machines of GitHub", file, image)
		}
	}
	if all < 5 {
		t.Fatalf("found %d images, so this proves nothing", all)
	}
}

// TestAnImageOfAnotherRegistryIsRefused wherever it is named: in a program, which
// may put the version after it, in a script, in a workflow and in a Dockerfile.
func TestAnImageOfAnotherRegistryIsRefused(t *testing.T) {
	old := "public.ecr.aws" + "/docker/library/busybox"
	for _, text := range []string{
		`	Busybox = "` + old + `:1.37.0@sha256:5b0d"`, `	image: "` + old + `@sha256:5b0d",`, `	image = "` + old + `:" + version`,
		"img='" + old + ":1.36@sha256:73aa'", "FROM " + old + ":1.36@sha256:73aa", "        uses: docker://" + old + ":1.36",
	} {
		if _, refused := imagesOf(text); !slices.Equal(refused, []string{old}) {
			t.Errorf("of %q it refuses %q", text, refused)
		}
	}
	if _, refused := imagesOf(`"registry.gitlab.com:5050` + `/a/b:1"`); len(refused) != 1 {
		t.Errorf("a port hides the registry")
	}
	for _, text := range []string{`"docker.io/library/busybox:1.36"`, "img='busybox:1.36@sha256:73aa'", `"registry.example/a:1"`, `"github.com/rhobuild/runpool/v2/check"`} {
		if _, refused := imagesOf(text); len(refused) > 0 {
			t.Errorf("of %q it refuses %q", text, refused)
		}
	}
}
