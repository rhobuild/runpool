// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package doctor

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/disk"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/isolation"
	"github.com/rhobuild/runpool/v2/internal/state"
)

const gib = 1 << 30

// world is a machine with nothing against it, on which a test changes what it wants.
type world struct {
	*testing.T
	engine *enginetest.Engine
	dir    string // of the state
	self   engine.Self
	file   *config.File
	files  []config.Files
	parts  controller.Parts
	from   error                                                // why there are no parts
	finds  func(ctx context.Context) (isolation.Verdict, error) // what the check does
	asked  []isolation.Asked
	github *simulator.GitHub
	via    http.RoundTripper // to that one, which takes this long for each answer
	slow   time.Duration

	mu    sync.Mutex
	names map[string]bool // that programs of the machine have
}

type given func() error

func (g given) Close() error { return g() }

func on(t *testing.T, facts engine.Facts, body func(w *world)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		w := &world{T: t, engine: enginetest.New(t, facts), dir: t.TempDir(), names: map[string]bool{}, github: simulator.New(simulator.Measured())}
		w.via = w.github.Transport(t)
		w.self = engine.Self{Container: "ours", OnMachine: true, Folders: map[string]string{filepath.Dir(w.dir): facts.Folder + "/volumes/state/_data"}}
		w.file = &config.File{
			Isolation: config.None, Reserve: config.Reserve{CPU: 1e9, Memory: 2 * gib, FreeDisk: 20 * gib},
			Profiles: []config.Profile{{Name: "standard", CPU: 2e9, Memory: 4 * gib}},
		}
		w.offers("github", simulator.Token, "", app)
		w.files = make([]config.Files, 1)
		w.finds = func(context.Context) (v isolation.Verdict, err error) { return v, nil }
		w.parts = controller.Parts{
			Engine: w.engine, Folder: w.dir, Image: w.engine.Add(engine.Image{}, nil), Read: func(ctx context.Context) (*state.Store, error) { return state.OpenReadOnly(ctx, w.dir) }, Log: slog.New(slog.DiscardHandler), Take: w.take, Via: w,
			Proc:  fstest.MapFS{"meminfo": {Data: []byte("SwapTotal: 0 kB\n")}, "net/unix": {Data: []byte("Num RefCount Protocol Flags Type St Inode Path\n")}},
			Disks: func(context.Context) ([]disk.Space, error) { return w.space(50 * gib), nil },
			Networks: func(context.Context) (hostnet.Networks, error) {
				return hostnet.Networks{Own: []netip.Prefix{netip.MustParsePrefix("192.168.1.7/32")}, Others: []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}}, nil
			},
			Check: func(ctx context.Context, _ capsule.Maker, a isolation.Asked) (isolation.Verdict, error) {
				w.asked = append(w.asked, a)
				return w.finds(ctx)
			},
		}
		body(w)
	})
}

func (w *world) space(free int64) []disk.Space {
	return []disk.Space{{Paths: []string{"/", w.dir}, FreeBytes: free, TotalBytes: 100 * gib}}
}

func (w *world) take(_ context.Context, instance string) (io.Closer, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.names[instance] {
		return nil, controller.ErrNotAlone
	}
	w.names[instance] = true
	return given(func() error { w.mu.Lock(); defer w.mu.Unlock(); delete(w.names, instance); return nil }), nil
}

// wrote gives the folder the state of a controller, with what that one did when it did something, which runs or
// not. The folder may have the state already.
func (w *world) wrote(runs bool, check func(tx *state.Tx) error) {
	w.Helper()
	store, err := state.Open(w.Context(), w.dir)
	if err != nil {
		w.Fatal(err)
	}
	if check != nil {
		err = store.Update(w.Context(), check)
	}
	if runs {
		w.parts.Proc.(fstest.MapFS)["net/unix"].Data = []byte("Num RefCount Protocol Flags Type St Inode Path\n" +
			"0000: 00000002 00000000 00010000 0001 01 1234 @runpool-controller-" + store.Instance() + "\n")
	}
	if err := errors.Join(err, store.Close()); err != nil {
		w.Fatal(err)
	}
}

// alters does to the state what no controller does.
func (w *world) alters(how string) {
	w.Helper()
	w.wrote(false, nil)
	db, err := sql.Open("sqlite", filepath.Join(w.dir, state.File))
	if err == nil {
		_, err = db.Exec(how)
	}
	if err := errors.Join(err, db.Close()); err != nil {
		w.Fatal(err)
	}
}

// looks gives the report as lines, each with its verdict, what it is of and its message.
func (w *world) looks(ctx context.Context) (lines string, all Report) {
	w.engine.Inside(w.self)
	Machine{Folder: w.dir, From: func(_ context.Context, f *config.File, _ string, _ *slog.Logger) (controller.Parts, error) {
		w.parts.File = f
		return w.parts, w.from
	}}.Look(ctx, w.file, w.files, func(one Finding) {
		lines += string(one.Verdict) + " " + one.About + ": " + one.Message + "\n"
		all = append(all, one)
	})
	return lines, all
}

// halved is an engine that does not list all that it has.
type halved struct{ *enginetest.Engine }

func (h halved) Owned(ctx context.Context, of engine.Owner) ([]engine.Object, error) {
	all, err := h.Engine.Owned(ctx, of)
	if of.Instance == engine.AnyInstance {
		err = errors.Join(err, errors.New("the volumes were not listed"))
	}
	return all, err
}

// TestAMachineIsJudged by each part of it, and one that is wrong hides nothing of the others. Fails is
// whether the command ends with a no, and unchecked that the machine was not checked by it.
func TestAMachineIsJudged(t *testing.T) {
	const waits = "not looked at the check of this machine: the engine and the container of this program have to be right first"
	for name, tc := range map[string]struct {
		facts            func(e *engine.Facts)
		change           func(w *world)
		says             []string
		fails, unchecked bool
	}{
		"all is right": {says: []string{"good the container engine: fake 29.10.1", "good the profile standard: ", "good the disks: ", "good the state: there is none yet",
			"good what Runpool 1.x left: nothing", "good the check of this machine: in the place of a job of the profile standard, which has to reach github.com:443, nothing got out"}},
		"the engine is silent": {change: func(w *world) { w.engine.Break(enginetest.Facts, enginetest.Never()) }, fails: true, unchecked: true,
			says: []string{"bad the container engine: ask the engine what it is: it did not answer in 30s", "not looked at the profile standard: ", "good the disks: ", "good the state: ", "not looked at what Runpool 1.x left: ", waits}},
		"the engine is silent, and a controller runs": {change: func(w *world) {
			w.wrote(true, (*state.Tx).RecordControllerStarted)
			w.engine.Break(enginetest.Facts, enginetest.Never())
		}, fails: true, unchecked: true,
			says: []string{"bad the container engine: ", "not looked at the profile standard: ", "not looked at what Runpool 1.x left: ", "not looked at the check of this machine: the controller that runs makes it before its first job"}},
		"there is no engine": {change: func(w *world) { w.from, w.parts.Engine = errors.New("no such socket"), nil }, fails: true, unchecked: true,
			says: []string{"bad the container engine: no such socket", "not looked at the profile standard: ", "good the disks: ", "not looked at what Runpool 1.x left: ", waits}},
		"an engine under the floor": {facts: func(e *engine.Facts) {
			e.Supported, e.Floor, e.Rootless, e.Cgroups, e.Outlives = false, "30.0.0", true, 1, false
		}, says: []string{"warning the container engine: fake 29.10.1 is not supported: the oldest that is supported is 30.0.0, and its daemon does not run as root, and its machine has cgroups 1",
			"warning the container engine: live-restore is off, so a restart of the engine ends the jobs that run"}},
		"an engine that remaps the users": {facts: func(e *engine.Facts) { e.Remapped, e.Walls = true, nil }, fails: true, unchecked: true,
			says: []string{"bad the check of this machine: this engine gives no job isolation: none"}},
		"a network of its own": {change: func(w *world) { w.self.OnMachine = false }, fails: true, unchecked: true,
			says: []string{"bad the container of this program: this program is not on the network of its machine", "good the profile standard: ", waits}},
		"a profile that is too large": {change: func(w *world) { w.file.Profiles[0].Memory = 31 * gib }, fails: true, unchecked: true,
			says: []string{"bad the profile standard: it can never run on this machine: it takes 31744 MiB of memory, and jobs may have 30720 MiB", "not looked at the check of this machine: no job of any profile could begin"}},
		"a disk that is low": {change: func(w *world) {
			w.parts.Disks = func(ctx context.Context) ([]disk.Space, error) {
				<-ctx.Done() // a third one hangs
				return append(w.space(10*gib), disk.Space{Paths: []string{"/other"}, FreeBytes: 50 * gib, TotalBytes: 100 * gib}), errors.New("another gave no answer")
			}
		}, fails: true, says: []string{"bad the disks: the disk of the images and the volumes and the state", "not looked at the disks: another gave no answer"}},
		"a state in the container": {change: func(w *world) { w.self.Folders = nil }, says: []string{"warning the state: the folder "}},
		"a state on another disk": {change: func(w *world) { w.self.Folders = map[string]string{w.dir: "/mnt/other"} },
			says: []string{"warning the disks: the state is in /mnt/other of this machine, and the engine keeps the volumes of the jobs in /var/lib/engine"}},
		"a state that is none": {change: func(w *world) {
			if err := os.WriteFile(filepath.Join(w.dir, state.File), []byte(strings.Repeat("no store ", 1000)), 0o600); err != nil {
				w.Fatal(err)
			}
		}, fails: true, unchecked: true, says: []string{"bad the state: ", "good the disks: ", "not looked at the scale sets: ", "not looked at the check of this machine: it is not made beside a controller, and nobody knows whether one runs"}},
		"a state on a disk that hangs": {change: func(w *world) {
			w.parts.Read = func(context.Context) (*state.Store, error) { <-w.Context().Done(); return nil, state.ErrNoState }
		}, fails: true, unchecked: true, says: []string{"not looked at the state: the disk did not answer in 30s for ", "good what Runpool 1.x left: nothing", "not looked at the scale sets: ", "not looked at the check of this machine: it is not made beside a controller"}},
		"a state on a disk that is slow": {change: func(w *world) {
			w.parts.Read = func(ctx context.Context) (*state.Store, error) {
				<-ctx.Done()
				return nil, errors.New("interrupted (9)")
			}
		}, fails: true, unchecked: true, says: []string{"not looked at the state: the disk did not answer in 30s for ", "not looked at the scale sets: ", "not looked at the check of this machine: it is not made beside a controller"}},
		"a state that may not be written": {change: func(w *world) {
			if os.Getuid() == 0 {
				w.Skip("root writes every file")
			}
			w.wrote(false, nil)
			if err := os.Chmod(filepath.Join(w.dir, state.File), 0o400); err != nil {
				w.Fatal(err)
			}
		}, fails: true, says: []string{"bad the state: no controller could have it: "}},
		"a version 1 that is still there": {change: func(w *world) {
			w.engine.Place(engine.KindVolume, "runpool-old", engine.Owner{Instance: "1a2b3c4d"}.Labels())
			w.engine.Place(engine.KindVolume, "runpool-new", engine.Owner{Instance: "5e6f7a8b", Part: engine.PartCache}.Labels())
			w.parts.Engine = halved{w.engine}
		}, fails: true, says: []string{"warning what Runpool 1.x left: the instance 1a2b3c4d has 1 ", "not looked at what Runpool 1.x left: not all was listed: the volumes were not listed"}},
		"an engine that lists nothing": {change: func(w *world) { w.engine.Break(enginetest.Owned, enginetest.Never()) }, fails: true, unchecked: true,
			says: []string{"not looked at what Runpool 1.x left: not all was listed: the engine did not list it in 30s", "not looked at the check of this machine: remove what a check of this machine left on it: "}},
		"an engine that removes nothing": {change: func(w *world) { w.engine.Break(enginetest.Remove, enginetest.Never()) },
			says: []string{"good the check of this machine: ", "warning the check of this machine: something of it is still there, which the next doctor or a controller that starts removes: "}},
		"networks that nobody can read": {change: func(w *world) { w.engine.Break(enginetest.Ranges, enginetest.Always(errors.New("no list"))) }, fails: true, unchecked: true,
			says: []string{"not looked at the check of this machine: the networks of the machine are not known: "}},
		"an image that is not here": {change: func(w *world) { w.parts.Image = "registry.example/runner:1" }, says: []string{"good the check of this machine: in the place of " +
			"a job of the profile standard, which has to reach github.com:443 (its image is not on this machine yet, so a proxy that it may name is not known), nothing got out"}},
		"a machine that lets a job out": {change: func(w *world) {
			w.finds = func(context.Context) (v isolation.Verdict, err error) {
				v.Failures = []isolation.Failure{{Property: isolation.HostHearsNoJob, Text: "a job reached 192.168.1.7:22"}, {Property: isolation.LimitsHold, Text: "a job had 9GiB"}}
				return v, nil
			}
		}, fails: true, says: []string{"bad the check of this machine: host_hears_no_job: a job reached 192.168.1.7:22", "bad the check of this machine: limits_hold: "}},
		"a check that hears not all": {change: func(w *world) {
			w.finds = func(context.Context) (v isolation.Verdict, err error) {
				v.Unheard = []string{"udp over IPv6"}
				return v, nil
			}
		}, says: []string{"good the check of this machine: in the place of a job of the profile standard, which has to reach github.com:443, nothing got out of its networks or over its limits. " +
			"It rests on the form of the networks alone for udp over IPv6"}},
		"a check that hangs": {change: func(w *world) {
			w.finds = func(ctx context.Context) (v isolation.Verdict, err error) { <-ctx.Done(); return v, context.Cause(ctx) }
		}, fails: true, says: []string{"not looked at the check of this machine: the check stands for a job of the profile standard, which has to reach github.com:443: the check did not end in 5m0s"}},
		"a controller that begins meanwhile": {change: func(w *world) {
			w.parts.Take = func(ctx context.Context, instance string) (io.Closer, error) {
				w.wrote(true, nil)
				return w.take(ctx, instance)
			}
		}, fails: true, unchecked: true, says: []string{"good the state: there is none yet", "not looked at the check of this machine: a controller began meanwhile"}},
		"a state that does not give its images": {change: func(w *world) { w.alters("ALTER TABLE runner_images RENAME TO others") }, fails: true, unchecked: true,
			says: []string{"not looked at the check of this machine: it stands in the place of a job, and the image of that one was not read in the state: "}},
		"a state that does not give its scale sets": {change: func(w *world) { w.alters("ALTER TABLE scale_sets RENAME TO others") }, fails: true,
			says: []string{"good the state: ", "not looked at the scale sets: "}},
		"a state that is damaged": {change: func(w *world) { w.alters("UPDATE host SET instance = '*'") }, fails: true,
			says: []string{"bad the state: ", "not looked at the scale sets: "}},
		"a controller that is stopped": {change: func(w *world) {
			w.wrote(false, func(tx *state.Tx) error { return tx.RecordIsolationCheck("none", nil, []string{"host_hears_no_job"}) })
		}, says: []string{", and is not damaged", "good the check of this machine: in the place of"}},
		"no list of who runs": {change: func(w *world) { w.wrote(false, nil); delete(w.parts.Proc.(fstest.MapFS), "net/unix") }, fails: true, unchecked: true,
			says: []string{"good the state: ", "not looked at the check of this machine: it is not made beside a controller, and nobody knows whether one runs: find out"}},
		"a refused configuration": {change: func(w *world) { w.file = nil }, fails: true, unchecked: true,
			says: []string{"good the container engine: ", "not looked at the profiles and the disks: ", "good the state: ", "not looked at GitHub: ", "not looked at the check of this machine: "}},
		"files that no disk gave": {change: func(w *world) { w.files = nil }, fails: true, unchecked: true,
			says: []string{"good the profile standard: ", "not looked at the check of this machine: it stands in the place of a job, and of no profile whose files are wrong"}},
	} {
		t.Run(name, func(t *testing.T) {
			facts := enginetest.Machine()
			facts.Outlives = true
			if tc.facts != nil {
				tc.facts(&facts)
			}
			on(t, facts, func(w *world) {
				if tc.change != nil {
					tc.change(w)
				}
				lines, all := w.looks(w.Context())
				if all.Failed() != tc.fails || len(w.asked) == 0 != tc.unchecked {
					w.Errorf("it is a no: %t, and it checked the machine %d times", all.Failed(), len(w.asked))
				}
				for _, one := range tc.says {
					if !strings.Contains(lines, one) {
						w.Errorf("it does not say %q", one)
					}
				}
				for _, one := range all {
					if one.Verdict == Good && slices.ContainsFunc(all, func(other Finding) bool {
						return other.About == one.About && (other.Verdict == Bad || other.Verdict == NotLookedAt)
					}) {
						w.Errorf("it is a yes and a no of %s", one.About)
					}
				}
				for line := range strings.Lines(lines) {
					if !strings.HasPrefix(line, "good") && !slices.ContainsFunc(tc.says, func(one string) bool { return strings.HasPrefix(line, one) }) {
						w.Errorf("nothing gave a reason to say %q", line)
					}
				}
				if t.Failed() {
					w.Logf("it says\n%s", lines)
				}
			})
		})
	}
}

// TestTheCheckLeavesNothing on the machine: neither what one that was killed left, nor its own once it has
// ended or a stop cut it. What is of another instance stays.
func TestTheCheckLeavesNothing(t *testing.T) {
	for name, cut := range map[string]bool{"at its end": false, "at a stop": true} {
		t.Run(name, func(t *testing.T) {
			on(t, enginetest.Machine(), func(w *world) {
				w.engine.Place(engine.KindNetwork, "runpool-doctor-uplink", engine.Owner{Instance: "doctor", Part: engine.PartUplink}.Labels())
				w.engine.Place(engine.KindVolume, "ours", engine.Owner{Instance: "1a2b3c4d", Part: engine.PartCache}.Labels())
				ctx, stop := context.WithCancel(w.Context())
				defer stop()
				before := w.engine.Left()[0].ID
				w.finds = func(ctx context.Context) (v isolation.Verdict, err error) {
					if a := w.asked[0].Job; a.Instance != "doctor" || a.Uplink.ID == before || !a.Uplink.Range.IsValid() {
						w.Errorf("the check is of %+v", a)
					}
					if cut {
						stop()
						time.AfterFunc(time.Second, func() { // the engine goes on with what it was asked for
							w.engine.Place(engine.KindNetwork, "runpool-doctor-check-tried", engine.Owner{Instance: "doctor", Part: engine.PartNetwork, Runner: "check"}.Labels())
						})
						return v, ctx.Err()
					}
					return v, nil
				}
				lines, all := w.looks(ctx)
				<-time.After(time.Second)
				if left := w.engine.Left(); len(left) != 1 || left[0].Name != "ours" || len(w.names) > 0 {
					w.Errorf("the machine has %+v, and the names %v", left, w.names)
				}
				if said := all[len(all)-1]; all.Failed() != cut || (said.About == "the rest") != cut || strings.Contains(lines, "context canceled") {
					w.Errorf("it says\n%s", lines)
				}
			})
		})
	}
}

// TestTwoOfThemNeverMeet: the second would remove what the first tries with.
func TestTwoOfThemNeverMeet(t *testing.T) {
	on(t, enginetest.Machine(), func(w *world) {
		w.finds = func(context.Context) (v isolation.Verdict, err error) {
			w.finds = func(context.Context) (isolation.Verdict, error) {
				w.Error("two of them checked at once")
				return v, nil
			}
			before := len(w.engine.Left())
			if lines, all := w.looks(w.Context()); !all.Failed() || !strings.Contains(lines, "another `runpool doctor` checks this machine now") {
				w.Errorf("beside another one it says\n%s", lines)
			}
			if len(w.engine.Left()) != before {
				w.Errorf("the machine has %+v", w.engine.Left())
			}
			return v, nil
		}
		w.looks(w.Context())
	})
}
