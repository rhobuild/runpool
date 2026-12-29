// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/status"
)

// works is what a controller writes that has nothing to do.
func works(tx *state.Tx) error {
	err := errors.Join(tx.RecordControllerStarted(), tx.RecordStarted(), tx.OpenAdmission())
	for _, name := range []state.LoopName{state.LoopSessions, state.LoopCount, state.LoopDisk, state.LoopNetwork, state.LoopRunner} {
		err = errors.Join(err, tx.RecordHeartbeat(name, ""))
	}
	return err
}

// stateWith gives a machine whose controller runs, with these changes in its state.
func stateWith(t *testing.T, changes ...func(tx *state.Tx) error) looked {
	t.Helper()
	at := looked{folder: t.TempDir()}
	store, err := state.Open(t.Context(), at.folder)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() }) // The controller has it while status looks.
	for _, change := range changes {
		if err := store.Update(t.Context(), change); err != nil {
			t.Fatal(err)
		}
	}
	at.proc = machineOf("0000000000000000: 00000002 00000000 00010000 0001 01 31337 @runpool-controller-" + store.Instance() + "\n")
	return at
}

// machineOf is the /proc of a machine with these programs that have a name on its network.
func machineOf(named string) fs.FS {
	return fstest.MapFS{"net/unix": {Data: []byte("Num RefCount Protocol Flags Type St Inode Path\n" + named)}}
}

// asks gives the code of a question to status, and what it says on each side.
func (at looked) asks(t *testing.T, words ...string) (code int, out, errs string) {
	t.Helper()
	var one, other bytes.Buffer
	c := Command{Out: &one, Err: &other}
	code = c.run(t.Context(), append([]string{"status"}, words...), c.status(at))
	return code, one.String(), other.String()
}

// TestAliveFailsOnlyForWhatARestartRepairs: a program that is started again for a refused credential, for a
// low disk or for a wrong configuration is started again for ever.
func TestAliveFailsOnlyForWhatARestartRepairs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at := stateWith(t, works, func(tx *state.Tx) error {
			return errors.Join(tx.CloseAdmission("disk_low", "10 GiB are free"), tx.RecordHeartbeat(state.LoopCount, "GitHub answers 500"),
				tx.RecordUnservedTargets([]state.UnservedTarget{{URL: "https://github.com/acme", ErrorInfo: state.ErrorInfo{Code: "credential_refused"}}}))
		})
		ask := func(want int) string {
			t.Helper()
			code, out, errs := at.asks(t, "--alive", "--config", "/none")
			if code != want || (errs != "") != (want != 0) || out != "" {
				t.Errorf("it ends with %d and says %q %q; want %d", code, out, errs, want)
			}
			return errs
		}
		ask(0)
		time.Sleep(state.Silence) //nolint:forbidigo // in a bubble it moves the simulated clock, and waits for no machine
		if says := ask(1); !strings.Contains(says, "sessions, count, disk, network, runner") {
			t.Errorf("it does not name the loops: %q", says)
		}
	})
}

// TestCheckNamesEachThing in a line of its own, in the state and in the configuration, and says nothing on
// a machine that is well. The document has the same things, and all the rest whatever is wrong. So has the
// page, which a person reads from its beginning.
func TestCheckNamesEachThing(t *testing.T) {
	path, lacks := written(t, asked), written(t, asked)
	if err := os.Remove(filepath.Join(filepath.Dir(lacks), "files", "one")); err != nil {
		t.Fatal(err)
	}
	refused := func(tx *state.Tx) error {
		return tx.RecordUnservedTargets([]state.UnservedTarget{{URL: "https://github.com/acme", ErrorInfo: state.ErrorInfo{Code: "credential_refused", Message: "it is old\nand \x1b[2J"}}})
	}
	well, wrong := stateWith(t, works), stateWith(t, works, refused)
	stopped := looked{well.folder, machineOf("")}
	for name, tc := range map[string]struct {
		at    looked
		path  string
		is    status.Controller
		lines []string // how each begins
	}{
		"all is well":            {well, path, status.Running, nil},
		"two things":             {wrong, path + ".old", status.Running, []string{`credential_refused: https://github.com/acme: it is old; and \x1b[2J, since 20`, "config_invalid: " + path + ".old: no controller starts "}},
		"a file is gone":         {well, lacks, status.Running, []string{"config_invalid: runpool-standard: a controller that starts "}},
		"the controller stopped": {stopped, path, status.Stopped, []string{"controller_stopped: no program has the name "}},
		"none ever began":        {looked{folder: filepath.Join(t.TempDir(), "none")}, path, status.NeverStarted, []string{"controller_stopped: "}},
	} {
		code, out, errs := tc.at.asks(t, "--check", "--config", tc.path)
		have, right := strings.SplitAfter(out, "\n"), true
		d := tc.at.tells(t, "--config", tc.path)
		for i, line := range tc.lines {
			right = right && i < len(have) && strings.HasPrefix(have[i], line) && i < len(d.Attention) && strings.HasPrefix(line, d.Attention[i].Code+": ")
		}
		if !right || len(have) != len(tc.lines)+1 || (code != 0) != (len(tc.lines) > 0) || errs != "" {
			t.Errorf("%s: it ends with %d and says %q %q; want %q", name, code, out, errs, tc.lines)
		}
		if d.Controller != tc.is || len(d.Attention) != len(tc.lines) || (len(d.Loops) == 5) != (tc.is != status.NeverStarted) {
			t.Errorf("%s: the document gives %+v; want the controller %s and %q", name, d, tc.is, tc.lines)
		}
		code, out, errs = tc.at.asks(t, "--config", tc.path)
		first, _, is := strings.Cut(out, "\nController: "+strings.ReplaceAll(string(tc.is), "_", " ")+"\n")
		for _, line := range tc.lines {
			what, _, _ := strings.Cut(line, ":")
			is = is && strings.Contains(first, "\n  "+what)
		}
		if !is || strings.HasPrefix(first, "Nothing ") != (tc.lines == nil) || code != 0 || errs != "" {
			t.Errorf("%s: the page ends with %d and is %q %q; want the controller %s after %q", name, code, out, errs, tc.is, tc.lines)
		}
	}
}

// tells gives the document, which comes whatever is wrong.
func (at looked) tells(t *testing.T, words ...string) (d status.Document) {
	t.Helper()
	code, out, errs := at.asks(t, append(words, "--json")...)
	if err := json.Unmarshal([]byte(out), &d); err != nil || code != 0 || errs != "" {
		t.Fatalf("it ends with %d and says %q %q: %v", code, out, errs, err)
	}
	return d
}

// TestTheDocumentHasWhatRan: the runners of now with their jobs, those that are over, and what they left.
func TestTheDocumentHasWhatRan(t *testing.T) {
	onMachine(t, func(m *machine) {
		store, err := state.Open(m.Context(), m.folder)
		m.must(err)
		m.must(store.Update(m.Context(), func(tx *state.Tx) error {
			return errors.Join(tx.RecordJobCompleted(1, "over-1", state.Job{RunID: 5, Result: "failed"}), tx.RecordEngine(state.Engine{ID: "one", Name: "docker", Version: "24.0.9", Architecture: "amd64", Capacity: state.Resources{NanoCPUs: 4e9, MemoryBytes: 8 << 30}}))
		}))
		m.must(store.Close())
		d := looked{m.folder, machineOf("")}.tells(m.T, "--config", m.config)
		if h := d.History; h.Total != 1 || len(h.Last) != 1 || h.Last[0].Name != "over-1" || h.Last[0].Job == nil {
			t.Errorf("of the history it gives %+v", h)
		}
		if len(d.Runners) != 2 || d.Runners[1].Job.RunID != 77 || len(d.CacheVolumes) != 1 || d.CacheVolumes[0].Name != m.cache {
			t.Errorf("it gives the runners %+v and the cache volumes %+v", d.Runners, d.CacheVolumes)
		}
		if e := d.Host.Engine; e == nil || e.Supported || e.Floor == "" {
			t.Errorf("of an engine that is too old it gives %+v", e)
		}
	})
}

// TestWhatCannotBeReadIsNoAnswer: a damaged state would pass for a machine that is well or on which no
// controller ever began, and a machine that nobody could ask for one that has stopped.
func TestWhatCannotBeReadIsNoAnswer(t *testing.T) {
	const page = "" // is what it prints with no option
	path := written(t, asked)
	folder := func(file, text string) looked {
		at := looked{folder: t.TempDir()}
		if err := os.WriteFile(filepath.Join(at.folder, file), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return at
	}
	fails := func(t *testing.T, at looked, says string, questions ...string) {
		t.Helper()
		for _, question := range questions {
			if code, out, errs := at.asks(t, append(strings.Fields(question), "--config", path)...); code != 1 || out != "" || !strings.Contains(errs, says) {
				t.Errorf("asked with %q it ends with %d and says %q %q; want %q", question, code, out, errs, says)
			}
		}
	}
	fails(t, folder(state.File, "a note"), state.ErrNotOurs.Error(), "--alive", "--check", "--json", page)
	fails(t, folder(state.File+"-wal", "a log"), state.ErrOnlyLog.Error(), "--alive", "--check", "--json", page)
	fails(t, looked{folder: t.TempDir()}, state.ErrNoState.Error(), "--alive")
	fails(t, looked{stateWith(t, works).folder, fstest.MapFS{}}, "find out whether a controller runs", "--check", "--json", page)
	damaged := state.File + ": " + state.ErrDamaged.Error()
	onMachine(t, func(m *machine) {
		store, err := state.OpenBeside(m.Context(), m.folder)
		m.must(err)
		m.must(errors.Join(store.Update(m.Context(), works), store.Close()))
		m.damage("sqlite_autoindex_cache_volumes_1") // It is in the way of no reading.
		at := looked{m.folder, machineOf("")}
		fails(m.T, at, damaged, "--check", "--json", page)
		if code, _, errs := at.asks(m.T, "--alive"); code != 0 {
			m.Errorf("a controller that works would be ended, and none starts with a damaged state: it ends with %d and says %q", code, errs)
		}
	})
	onMachine(t, func(m *machine) {
		m.isOfAll()
		fails(m.T, looked{m.folder, machineOf("")}, state.ErrDamaged.Error(), "--check", "--json", page)
	})
	onMachine(t, func(m *machine) {
		m.damage("loops")
		fails(m.T, looked{folder: m.folder}, damaged, "--alive")
	})
	if code, _, _ := stateWith(t, works).asks(t, "--check", "--alive"); code != 2 {
		t.Errorf("of two questions it answers one alone, and ends with %d", code)
	}
}

// hangs is a disk that gives no answer until the test is over.
type hangs struct {
	fs.FS
	over <-chan struct{}
}

func (h hangs) Open(name string) (fs.File, error) {
	<-h.over
	return h.FS.Open(name)
}

// TestADiskThatHangsHoldsNoQuestion, or whoever asks each minute would have one more each time that does not end.
// It says where all is that it was reading.
func TestADiskThatHangsHoldsNoQuestion(t *testing.T) {
	path := written(t, asked)
	synctest.Test(t, func(t *testing.T) {
		at, began := stateWith(t, works), time.Now()
		at.proc = hangs{at.proc, t.Context().Done()}
		code, out, errs := at.asks(t, "--check", "--config", path)
		says := "in 30s: the state is in " + at.folder + ", and the configuration is " + path
		if took := time.Since(began); code != 1 || out != "" || !strings.Contains(errs, says) || took > 40*time.Second {
			t.Errorf("after %s it ends with %d and says %q %q; want %q", took, code, out, errs, says)
		}
		// One that is only slow is given up by SQLite, which says no more than this.
		_, err := inTime(t.Context(), looks, "the state is there", func(ctx context.Context) (none struct{}, err error) {
			<-ctx.Done()
			return none, errors.New("interrupted (9)")
		})
		if err == nil || !strings.Contains(err.Error(), "in 30s: the state is there") {
			t.Errorf("of a disk that is slow it says %v", err)
		}
	})
}
