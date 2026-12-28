package version

import "testing"

// TestOnlyTheReleaseOfTheTagPasses: each version here is one that Go
// writes into a program. Two equal texts do not make a release.
func TestOnlyTheReleaseOfTheTagPasses(t *testing.T) {
	for _, test := range []struct {
		version, tag string
		passes       bool
	}{
		{"v2.0.0-rc.1", "v2.0.0-rc.1", true},
		{"v2.0.0-rc.1+dirty", "v2.0.0-rc.1", false},
		{"(devel)", "v2.0.0-rc.1", false},
		{"(devel)", "(devel)", false},
		{"", "", false},
		{"v2", "v2", false},
		{"v2.0.0+dirty", "v2.0.0+dirty", false},
		{"v2.0.0-20261225032013-6de1afefccfb", "v2.0.0-20261225032013-6de1afefccfb", false},
	} {
		if err := (Info{Version: test.version}).CheckRelease(test.tag); (err == nil) != test.passes {
			t.Errorf("%q for the tag %q: %v", test.version, test.tag, err)
		}
	}
}
