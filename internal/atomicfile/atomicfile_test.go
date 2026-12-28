package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAReplacedFileIsNeverReadHalfWritten: a reader in another process has no lock, and would take
// an empty file for an answer.
func TestAReplacedFileIsNeverReadHalfWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc")
	short, long := "2", strings.Repeat("9", 4096)
	if err := Replace(path, []byte(short), 0o600, -1, -1); err != nil {
		t.Fatal(err)
	}
	written := make(chan error)
	for _, text := range []string{short, long} { // two writers at once, each with a file of his own
		go func() {
			var failed error
			for range 200 {
				failed = errors.Join(failed, Replace(path, []byte(text), 0o600, -1, -1))
			}
			written <- failed
		}()
	}
	for writers := 2; writers > 0; {
		select {
		case err := <-written:
			if err != nil {
				t.Error(err)
			}
			writers--
		default:
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != short && string(got) != long {
			t.Errorf("a reader found %d bytes, %v", len(got), err)
		}
	}
}

// TestAFailedReplaceLeavesNothingBehind, and the file as it was.
func TestAFailedReplaceLeavesNothingBehind(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may give a file any owner")
	}
	path := filepath.Join(t.TempDir(), "doc")
	if err := Replace(path, []byte("in force"), 0o640, -1, -1); err != nil {
		t.Fatal(err)
	}
	if err := Replace(path, []byte("next"), 0o600, 0, 0); err == nil { // which fails once the other file is written
		t.Fatal("it was given to root")
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Errorf("the folder has %v, %v", entries, err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "in force" {
		t.Errorf("the file reads %q, %v", got, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("the file is %v, %v", info, err)
	}
}
