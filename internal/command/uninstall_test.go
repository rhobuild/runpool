// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// machine has one instance, whose controller has stopped: a runner with a job, the scale set of that one,
// a cache volume and two images. Two other runners of that set had one and are over, and GitHub may still
// have the second of them. A configuration has the credential
// that made the set.
type machine struct {
	*testing.T
	*enginetest.Engine
	installed
	instance, cache, config string

	github *simulator.GitHub
	client *githubactions.Client
	set    githubactions.Set
	runner githubactions.JITConfig // of the one with a job
}

func onMachine(t *testing.T, body func(m *machine)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		m := &machine{T: t, Engine: enginetest.New(t, enginetest.Machine()), github: simulator.New(simulator.Measured())}
		m.installed = installed{t.TempDir(), func(context.Context) (engine.Engine, error) { return m.Engine, nil }, alone, sweeps, m.github.Transport(t)}
		m.configures()
		store, err := state.Open(t.Context(), m.folder)
		m.must(err)
		m.instance = store.Instance()
		t.Cleanup(func() { store.Close() })
		m.must(store.Update(t.Context(), func(tx *state.Tx) error {
			if err := errors.Join(tx.RecordEngine(engineOf(enginetest.Machine())), tx.ProposeImage(state.NewImage{Reference: "java:21", Digest: "sha256:1"}),
				tx.RecordImageCheckPassed("java:21", "sha256:1", "2.339.1"), tx.MakeImageCurrent("java:21", "sha256:1"),
				tx.ProposeImage(state.NewImage{Reference: "go:1", Digest: "sha256:2", Preexisting: true})); err != nil {
				return err
			}
			set, err := tx.EnsureScaleSet(state.NewScaleSet{
				Target:      state.Target{Server: "github.com", Scope: address.Repository, GitHubID: m.github.Number("acme/app"), URL: "https://github.com/acme/app"},
				RunnerGroup: state.RunnerGroup{GitHubID: 1}, Profile: "linux", Architecture: "x64"})
			if err != nil {
				return err
			}
			if m.set, err = m.client.MakeSet(t.Context(), 1, set.Name, []string{"linux"}); err != nil {
				return err
			}
			size := state.Resources{NanoCPUs: 1e9, MemoryBytes: 1 << 30}
			ask := state.NewRunner{Purpose: state.ForJob, ScaleSetID: set.ID, ImageReference: "java:21", ImageDigest: "sha256:1", Size: size}
			for n, name := range []string{"over-1", "left-1"} {
				ask.Name = name
				over, err := tx.AddRunner(ask, size)
				if err := errors.Join(err, tx.MarkRunnerProvisioned(over.ID), tx.MarkRunnerRegistered(over.ID, int64(7+n), time.Now().Add(time.Hour)),
					tx.RecordRunnerBusy(over.ID, time.Now()), tx.MarkRunnerFinished(over.ID, state.End{}), tx.MarkRunnerRemoved(over.ID)); err != nil {
					return err
				}
				if n == 0 {
					if err := tx.RecordRunnerAbsent(over.ID); err != nil {
						return err
					}
				}
			}
			ask.Name = "linux-1"
			r, err := tx.AddRunner(ask, size)
			if err != nil {
				return err
			}
			if m.runner, err = m.client.NewRunner(t.Context(), m.set.ID, ask.Name, "_work"); err != nil {
				return err
			}
			m.cache, err = tx.TakeVolume(r.ID)
			return errors.Join(err, tx.RecordVolumeSize(m.cache, 3<<30), tx.MarkScaleSetServing(set.ID, m.set.ID), tx.MarkRunnerProvisioned(r.ID),
				tx.MarkRunnerRegistered(r.ID, int64(m.runner.RunnerID), time.Now().Add(time.Hour)), tx.RecordRunnerBusy(r.ID, time.Now()),
				tx.RecordJobStarted(set.ID, r.Name, state.Job{Repository: "acme/tools", RunID: 77}))
		}))
		m.must(store.Close())
		body(m)
	})
}

// engineOf is an engine as the controller writes it down.
func engineOf(f engine.Facts) state.Engine {
	return state.Engine{ID: f.ID, Name: f.Name, Architecture: f.Architecture}
}

// alone gives the state of an instance to a command that takes the place of its controller, on a machine
// with no other one: only Linux has the names by which two of them would meet.
func alone(ctx context.Context, dir, instance string, _ controller.Engine) (*state.Store, error) {
	return state.OpenExisting(ctx, dir, only(instance))
}

// only takes the place of the controller of one instance, as controller.TakeState does.
type only string

func (o only) Claim(_ context.Context, found string) (io.Closer, error) {
	if found != string(o) {
		return nil, controller.ErrOtherInstance
	}
	return io.NopCloser(nil), nil
}
func (only) Free(context.Context, string) {}

// sweeps removes what a check of the machine left, on a machine with no other one too.
func sweeps(ctx context.Context, e engine.Engine) error {
	return controller.Parts{Engine: e, Take: func(context.Context, string) (io.Closer, error) { return io.NopCloser(nil), nil }}.Sweep(ctx)
}

// configures writes the configuration, and a client by its credential.
func (m *machine) configures() {
	m.Helper()
	token := filepath.Join(m.TempDir(), "token")
	m.config = filepath.Join(filepath.Dir(token), "config.yaml")
	text := strings.Replace(strings.Replace(asked, "/run/token", token, 1), ", files: {/etc/hosts.d/one: one}", "", 1)
	m.must(errors.Join(os.WriteFile(token, []byte(simulator.Token), 0o600), os.WriteFile(m.config, []byte(text), 0o600)))
	var err error
	m.client, err = githubactions.NewClient(githubactions.ClientConfig{ConfigURL: "https://github.com/acme/app",
		Credential: credential.Secret{Token: secret.Hide(simulator.Token)}, Transport: m.via})
	m.must(err)
	m.Cleanup(m.client.Close)
}

func (m *machine) must(err error) {
	m.Helper()
	if err != nil {
		m.Fatal(err)
	}
}

// types gives the code of a command, and what it says on each side.
func (m *machine) types(words ...string) (code int, out, errs string) {
	return m.typesFor(m.Context(), words...)
}

func (m *machine) typesFor(ctx context.Context, words ...string) (code int, out, errs string) {
	var shown, told bytes.Buffer
	c := Command{Out: &shown, Err: &told}
	code = c.run(ctx, append([]string{"uninstall"}, words...), c.uninstall(m.installed))
	return code, shown.String(), told.String()
}

// files are those of the folder of the state.
func (m *machine) files() map[string]string {
	m.Helper()
	all := map[string]string{}
	names, err := os.ReadDir(m.folder)
	m.must(err)
	for _, name := range names {
		text, err := os.ReadFile(filepath.Join(m.folder, name.Name()))
		m.must(err)
		all[name.Name()] = string(text)
	}
	return all
}

// TestAllThatTheInstanceHasIsShown once, also what no row of the state tells. Nothing is of a runner that
// nobody has any more, nor of another instance, whose name begins the same, and nothing is an order to the
// terminal.
func TestAllThatTheInstanceHasIsShown(t *testing.T) {
	onMachine(t, func(m *machine) {
		caches := engine.Owner{Instance: m.instance, Part: engine.PartCache}.Labels()
		m.Place(engine.KindVolume, m.cache, caches)
		m.Place(engine.KindVolume, "forgotten-cache", caches)
		m.Place(engine.KindNetwork, "forgotten", engine.Owner{Instance: m.instance, Part: engine.PartNetwork, Runner: "linux-0\x1b[2J"}.Labels())
		m.Place(engine.KindVolume, "by-hand", engine.Owner{Instance: m.instance}.Labels())
		m.Place(engine.KindNetwork, "of-another", engine.Owner{Instance: m.instance + "0", Part: engine.PartUplink}.Labels())
		code, out, errs := m.types()
		if code != 0 || errs != "" || strings.Contains(out, "of-another") || strings.Contains(out, "over-1") || strings.Count(out, m.cache) != 1 ||
			strings.Count(out, "has a job") != 1 || strings.Contains(out, "\x1b") {
			t.Errorf("it ends with %d, and says %q and\n%s", code, errs, out)
		}
		for _, line := range [][]string{
			{"linux-1", "has a job", "acme/tools", "77"}, {"left-1", "GitHub may still have it"}, {"linux.x64." + m.instance, "https://github.com/acme/app", "serving"},
			{m.cache, "3.0 GiB"}, {"java:21", "sha256:1"}, {"go:1", "sha256:2", "stays"}, {"network", "forgotten", "linux-0"}, {"volume", "forgotten-cache"},
			{"volume", "by-hand", "stays"},
		} {
			if !shows(out, line) {
				t.Errorf("no line has %q in\n%s", line, out)
			}
		}
	})
}

// shows says whether one line has all of some words.
func shows(text string, words []string) bool {
lines:
	for line := range strings.Lines(text) {
		for _, word := range words {
			if !strings.Contains(line, word) {
				continue lines
			}
		}
		return true
	}
	return false
}

// TestWhatIsNotReadIsTold, and passes neither for all nor for nothing.
func TestWhatIsNotReadIsTold(t *testing.T) {
	for name, tc := range map[string]struct {
		breaks func(m *machine)
		shows  []string
	}{
		"an engine that gives a part": {func(m *machine) {
			m.engine = func(context.Context) (engine.Engine, error) { return partly{m.Engine}, nil }
		}, []string{errPart.Error(), "linux-1", "forgotten"}},
		"an engine that is silent": {func(m *machine) { m.Break(enginetest.Owned, enginetest.Never()) }, []string{"it did not answer in 30s", "linux-1"}},
		"a damage that no read meets": {func(m *machine) { m.damage("sqlite_autoindex_cache_volumes_1") },
			[]string{state.ErrDamaged.Error(), "linux-1", "3.0 GiB", "forgotten"}},
		"a text that is damaged":  {func(m *machine) { m.misspells() }, []string{state.ErrDamaged.Error(), "its runners", "java:21", "forgotten"}},
		"a table that is damaged": {func(m *machine) { m.damage("runners") }, []string{state.ErrDamaged.Error(), "its runners", "java:21", "forgotten"}},
	} {
		t.Run(name, func(t *testing.T) {
			onMachine(t, func(m *machine) {
				m.Place(engine.KindNetwork, "forgotten", engine.Owner{Instance: m.instance, Part: engine.PartNetwork, Runner: "linux-0"}.Labels())
				tc.breaks(m)
				code, out, _ := m.types()
				for _, text := range tc.shows {
					if code != 1 || !strings.Contains(out, text) {
						t.Errorf("it ends with %d, and with no %q in\n%s", code, text, out)
					}
				}
			})
		})
	}
}

// partly is an engine that cannot read one of the things of an instance.
type partly struct{ *enginetest.Engine }

var errPart = errors.New("a network has no answer")

func (e partly) Owned(ctx context.Context, of engine.Owner) ([]engine.Object, error) {
	all, err := e.Engine.Owned(ctx, of)
	return all, errors.Join(err, errPart)
}

// damage fills the first page of a table or an index with what no page has, as a disk that lost it leaves it.
func (m *machine) damage(name string) {
	m.Helper()
	path := filepath.Join(m.folder, state.File)
	db, err := sql.Open("sqlite", path)
	m.must(err)
	var page, size int64
	m.must(db.QueryRow(`SELECT rootpage, page_size FROM sqlite_schema, pragma_page_size WHERE name = ?`, name).Scan(&page, &size))
	m.must(db.Close())
	text, err := os.ReadFile(path)
	m.must(err)
	copy(text[(page-1)*size:page*size], bytes.Repeat([]byte{0xff}, int(size)))
	m.must(os.WriteFile(path, text, 0o600))
}

// misspells changes a letter in what the state says of a job, which SQLite takes for a text like any other.
func (m *machine) misspells() {
	m.Helper()
	path := filepath.Join(m.folder, state.File)
	text, err := os.ReadFile(path)
	m.must(err)
	m.must(os.WriteFile(path, bytes.ReplaceAll(text, []byte(`"repository":"acme/tools"`), []byte(`"repositorx":"acme/tools"`)), 0o600))
}

// isOfAll has the state say the word for every instance in the place of its own name.
func (m *machine) isOfAll() {
	m.Helper()
	db, err := sql.Open("sqlite", filepath.Join(m.folder, state.File))
	m.must(err)
	_, err = db.Exec("UPDATE host SET instance = ?", engine.AnyInstance)
	m.must(errors.Join(err, db.Close()))
}

// TestAStateOfEveryInstanceIsRefused: its one word stands for all of them in a question to the engine.
func TestAStateOfEveryInstanceIsRefused(t *testing.T) {
	onMachine(t, func(m *machine) {
		m.isOfAll()
		if code, out, errs := m.types(); code != 1 || out != "" || !strings.Contains(errs, state.ErrDamaged.Error()) {
			t.Errorf("it ends with %d, and says %q and\n%s", code, errs, out)
		}
	})
}

// TestAChangeThatWasCutIsLeftToServe, which undoes it once it has the folder and its instance. Until then
// the state may say half of a change.
func TestAChangeThatWasCutIsLeftToServe(t *testing.T) {
	onMachine(t, func(m *machine) {
		m.cut()
		before := m.files()
		for _, words := range [][]string{nil, {"--confirm", m.instance, "--scale-sets", "keep"}} {
			code, out, errs := m.types(words...)
			if code != 1 || out != "" || !strings.Contains(errs, "`runpool serve` undoes it when it starts") {
				t.Errorf("with %q it ends with %d, and says %q and %q", words, code, out, errs)
			}
		}
		if !maps.Equal(m.files(), before) {
			t.Error("the folder of the state changed")
		}
	})
}

// cut puts in the place of the state a copy of it that was made within a change, with a journal beside it.
func (m *machine) cut() {
	m.Helper()
	db, err := sql.Open("sqlite", filepath.Join(m.folder, state.File))
	m.must(err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA journal_mode = DELETE; PRAGMA cache_size = 1; BEGIN; UPDATE host SET instance = 'half';
		UPDATE runners SET name = name || hex(zeroblob(100000))`)
	m.must(err)
	half := m.TempDir()
	m.must(os.CopyFS(half, os.DirFS(m.folder)))
	m.folder = half
}
