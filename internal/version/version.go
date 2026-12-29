// Package version says which commit this program was built from. Go
// writes it into the program from the history of the source, so nothing
// hands it to the build, and no two parts of the program can state
// different ones.
package version

import "runtime/debug"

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
