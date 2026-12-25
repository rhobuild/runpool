package consistency

import (
	"bytes"
	"os"
	"slices"
	"testing"
)

// binaryFiles are the tracked files that are not text, each with the
// reason it cannot be.
var binaryFiles = map[string]string{
	"internal/store/testdata/v1.0.0.db": "the database a released version wrote, which the first migration is tested on",
}

// TestEveryBinaryFileIsTrackedOnPurpose: `go build` leaves its output in
// the directory it is run from, under the name of the package, and
// `git add` takes it along with whatever else the commit is about. A
// reviewer sees one line for it. The rule git itself applies, a NUL byte
// in the first 8000, tells such a file from text without knowing which
// system it was built for.
func TestEveryBinaryFileIsTrackedOnPurpose(t *testing.T) {
	var found []string
	for _, file := range tracked(t) {
		body, err := os.ReadFile(repoPath(file))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.IndexByte(body[:min(len(body), 8000)], 0) < 0 {
			continue
		}
		found = append(found, file)
		if binaryFiles[file] == "" {
			t.Errorf("%s is a binary file that nothing says why it is tracked: "+
				"remove it if a build left it there, or name it in binaryFiles with its reason", file)
		}
	}
	for file := range binaryFiles {
		if !slices.Contains(found, file) {
			t.Errorf("binaryFiles names %s, which is not a tracked binary file", file)
		}
	}
}
