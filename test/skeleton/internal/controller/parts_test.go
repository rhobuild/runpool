// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"archive/tar"
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/iptables"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/order"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/witness"
)

func TestATaskThatIsNotWholeIsRefused(t *testing.T) {
	const whole = `{"name":"a","image":"b","lane":"c","patience":1,"limit":1,"plan":{"do":"steps","exit":0}}`
	for name, test := range map[string]struct {
		text  string
		taken bool
	}{
		"whole":         {whole, true},
		"with no name":  {strings.Replace(whole, `"a"`, `""`, 1), false},
		"with no image": {strings.Replace(whole, `"b"`, `""`, 1), false},
		"with no lane":  {strings.Replace(whole, `"c"`, `""`, 1), false},
		"with no limit": {strings.Replace(whole, `"limit":1`, `"limit":0`, 1), false},
		"with a field":  {strings.Replace(whole, "{", `{"more":1,`, 1), false},
		"that was cut":  {whole[:20], false},
	} {
		path := filepath.Join(t.TempDir(), "task.json")
		if err := os.WriteFile(path, []byte(test.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadTask(path); (err == nil) != test.taken {
			t.Errorf("a task %s: %v", name, err)
		}
	}
}

func TestTheJournalOutlivesACut(t *testing.T) {
	path := filepath.Join(t.TempDir(), JournalName)
	journal, past, err := OpenJournal(path, io.Discard)
	if err != nil || len(past) > 0 {
		t.Fatalf("a new journal has %v, %v", past, err)
	}
	for _, what := range []string{Began, Sent} {
		if err := journal.Write(Event{What: what}); err != nil {
			t.Fatal(err)
		}
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(`{"what":"en`); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	_, past, err = OpenJournal(path, io.Discard)
	if err != nil || len(past) != 2 || past[1].What != Sent || past[1].At.IsZero() {
		t.Errorf("%+v, %v", past, err)
	}
	if err := os.WriteFile(path, []byte("no line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := OpenJournal(path, io.Discard); err == nil {
		t.Error("a journal that cannot be read was taken for a new one")
	}
}

func TestTheControllerFindsItsOwnContainer(t *testing.T) {
	one, two := strings.Repeat("1a", 32), strings.Repeat("2b", 32)
	mount := func(id, file string) string {
		return "700 690 8:1 /var/lib/docker/containers/" + id + "/" + file + " /etc/" + file + " rw,relatime - ext4 /dev/root rw\n"
	}
	other := "701 690 8:1 /var/lib/docker/volumes/state/_data /var/lib/runpool rw - ext4 /dev/root rw\n"
	for _, test := range []struct{ name, mounts, id string }{
		{"all three", other + mount(one, "hostname") + mount(one, "hosts") + mount(one, "resolv.conf"), one},
		{"one of them is another's", mount(one, "hostname") + "702 690 8:1 /home/me/hosts /etc/hosts rw - ext4 /dev/root rw\n", one},
		{"they name two", mount(one, "hostname") + mount(two, "hosts"), ""},
		{"another place names one", strings.Replace(mount(one, "hostname"), "/etc/hostname", "/mnt/hostname", 1), ""},
		{"none", other, ""},
	} {
		if got, err := ownID(test.mounts); got != test.id || (err == nil) != (test.id != "") {
			t.Errorf("%s: %q, %v", test.name, got, err)
		}
	}
}

func FuzzOwnID(f *testing.F) {
	f.Add("700 690 8:1 /containers/" + strings.Repeat("1a", 32) + "/hosts /etc/hosts rw - ext4 /dev/root rw\n")
	f.Fuzz(func(t *testing.T, mounts string) {
		if id, err := ownID(mounts); err == nil && len(id) != 64 {
			t.Errorf("%q is no ID", id)
		}
	})
}

// ownRoot is a folder with what the controller's image holds.
func ownRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, path := range []string{HelperPath, StandInPath, ToolsPath + "/" + iptables.Program} {
		if err := os.MkdirAll(filepath.Dir(root+path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(root+path, []byte(path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestWhatACapsuleIsGivenIsRootsAlone(t *testing.T) {
	o := order.Order{
		Version: order.Version, Gateway: netip.MustParseAddr("10.1.0.2"), User: "runner", Folder: "/home/runner",
		Runner: []string{"/run"}, Listener: "/listener", Wait: 1,
	}
	for _, aside := range []bool{false, true} {
		folder, another := order.BinFolder, order.AsideFolder
		if aside {
			folder, another = another, folder
		}
		out, err := delivery(ownRoot(t), o, aside)
		if err != nil {
			t.Fatal(err)
		}
		found := make(map[string]*tar.Header)
		for archive := tar.NewReader(out); ; {
			header, err := archive.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			found["/"+strings.TrimSuffix(header.Name, "/")] = header
			if header.Uid != 0 || header.Gid != 0 || header.Typeflag != tar.TypeSymlink && header.Mode&0o022 != 0 {
				t.Errorf("%s is of %d:%d with %o", header.Name, header.Uid, header.Gid, header.Mode)
			}
			if strings.HasPrefix("/"+header.Name, another+"/") {
				t.Errorf("%s lies where it is not to be found", header.Name)
			}
		}
		// The order names whom the job runs as, and is of no use to him.
		if got := found[order.Path]; got == nil || got.Mode != 0o600 {
			t.Errorf("the order is %+v", got)
		}
		for _, name := range iptables.Names() {
			if got := found[folder+"/"+name]; got == nil || got.Linkname != iptables.Program {
				t.Errorf("%s/%s is %+v", folder, name, got)
			}
		}
		for _, path := range []string{order.HelperPath, order.StandInPath, folder + "/" + iptables.Program} {
			if got := found[path]; got == nil || got.Mode != 0o755 {
				t.Errorf("%s is %+v", path, got)
			}
		}
	}
}

func TestTheWordsOfACapsuleHaveLimits(t *testing.T) {
	busy := `{"word":"busy"}` + "\n"
	long := strings.Repeat("x", order.MaxLine) + "\n"
	for _, test := range []struct {
		name  string
		given []string
		words int
		told  int
	}{
		{"in pieces", []string{busy[:5], busy[5:] + busy[:1], busy[1:]}, 2, 0},
		{"a line over the limit", []string{long, busy}, 1, 1},
		{"a line over the limit in pieces", []string{long[:3000], long[3000:], busy}, 1, 1},
		{"a line with no end", []string{long[:3000], long[:3000], long[:3000]}, 0, 1},
		{"no word", []string{"hello\n", busy}, 1, 1},
		{"a word that is not known", []string{`{"word":"more"}` + "\n"}, 0, 1},
		{"without end", []string{strings.Repeat(busy, wordBytes/len(busy)), strings.Repeat(busy, 9000)}, wordBytes / len(busy), 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				words, told := 0, 0
				e := &ear{word: func(order.Word) { words++ }, tell: func(string) { told++ }}
				give := func(text string) {
					t.Helper()
					if size, err := e.Write([]byte(text)); size != len(text) || err != nil {
						t.Fatalf("it took %d of %d bytes, %v", size, len(text), err)
					}
				}
				for _, piece := range test.given {
					give(piece)
					if len(e.line) > order.MaxLine {
						t.Errorf("it keeps a line of %d bytes", len(e.line))
					}
				}
				if words != test.words || told != test.told {
					t.Errorf("%d words and %d remarks", words, told)
				}
				// A new time begins, and it hears again from the next line on.
				time.Sleep(wordWindow) //nolint:forbidigo // the time is that of the bubble, and what is tried is that it goes by
				give("\n" + busy)
				if words != test.words+1 {
					t.Errorf("%d words after a new time began", words)
				}
			})
		})
	}
}

func TestBothFormsProveAndOneIsTooMany(t *testing.T) {
	addresses := []netip.Addr{netip.MustParseAddr("10.1.0.1"), netip.MustParseAddr("10.2.0.1")}
	tries := witness.Plan(addresses, 7)
	heard := tries[:3] // Both forms of the first address, and one of the second.
	if got := calls(tries, heard); got.Made != 4 || !slices.Equal(got.Arrived, addresses[:1]) {
		t.Errorf("what had to arrive: %+v", got)
	}
	if got := anyOf(tries, heard); got.Made != 4 || !slices.Equal(got.Arrived, addresses) {
		t.Errorf("what must not: %+v", got)
	}
}
