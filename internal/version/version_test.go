package version

import (
	"strings"
	"testing"
)

// TestOnlyTheReleaseOfTheTagPasses: each version here is one that Go
// writes into a program, and all but the first are not the release.
func TestOnlyTheReleaseOfTheTagPasses(t *testing.T) {
	const tag = "v2.0.0-rc.1"
	if err := (Info{Version: tag}).CheckRelease(tag); err != nil {
		t.Errorf("the release itself is refused: %v", err)
	}
	for what, version := range map[string]string{
		"a changed tree":           tag + "+dirty",
		"another tag":              "v2.0.0",
		"a commit after the tag":   "v2.0.0-rc.1.0.20261225032013-6de1afefccfb",
		"a build with no history":  "(devel)",
		"a program without a word": "",
	} {
		if err := (Info{Version: version}).CheckRelease(tag); err == nil {
			t.Errorf("%s (%q) passes for %s", what, version, tag)
		}
	}
}

// TestATagThatNoReleaseHasIsRefused, also when the program says the same:
// two equal strings do not make a release.
func TestATagThatNoReleaseHasIsRefused(t *testing.T) {
	for _, tag := range []string{
		"", "(devel)", "2.0.0", "v2", "v2.0", "v02.0.0", "v2.0.0.0", "latest",
		"v2.0.0+dirty", "v2.0.0+build.5", "v2.0.0-20261225032013-6de1afefccfb",
	} {
		err := (Info{Version: tag}).CheckRelease(tag)
		if err == nil || !strings.Contains(err.Error(), "not the tag of a release") {
			t.Errorf("CheckRelease(%q) = %v; want the tag refused", tag, err)
		}
	}
}
