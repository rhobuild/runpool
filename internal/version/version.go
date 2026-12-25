// Package version says which commit this program was built from. Go
// writes it into the program from the history of the source, so nothing
// hands it to the build, and no two parts of the program can state
// different ones.
package version

import (
	"fmt"
	"runtime/debug"

	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// Info is what Go wrote into a program.
type Info struct {
	// Version is the tag of the commit. A commit with no tag has a
	// version made from the tag before it, its date and its hash, and
	// `+dirty` ends the version of a tree that was changed. It is
	// "(devel)" when Go did not look at the history, as in `go run`.
	Version string
	Commit  string
	// CommitTime is the date of the commit and not of the build, so two
	// builds of one commit are the same bytes.
	CommitTime string
	Dirty      bool
}

// Read gives the version of the running program.
func Read() Info {
	program := Info{Version: "(devel)"}
	build, ok := debug.ReadBuildInfo()
	if !ok {
		return program
	}
	if build.Main.Version != "" {
		program.Version = build.Main.Version
	}
	for _, setting := range build.Settings {
		switch setting.Key {
		case "vcs.revision":
			program.Commit = setting.Value
		case "vcs.time":
			program.CommitTime = setting.Value
		case "vcs.modified":
			program.Dirty = setting.Value == "true"
		}
	}
	return program
}

// CheckRelease refuses a program that is not the release that tag names.
// The two are compared whole: a build of a changed tree, of a commit with
// no tag and of another tag all have a version that SemVer accepts.
func (i Info) CheckRelease(tag string) error {
	// Canonical completes `v2` and takes the build metadata away, so
	// only the whole form of a version comes back as it went in.
	if tag == "" || semver.Canonical(tag) != tag || module.IsPseudoVersion(tag) {
		return fmt.Errorf("%q is not the tag of a release, which looks like v2.0.0 or v2.0.0-rc.1", tag)
	}
	if i.Version != tag {
		return fmt.Errorf("this program is %s, and not %s: a release is built from its own tag, with no file changed", i.Version, tag)
	}
	return nil
}
