// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/config/scalar"
	"github.com/rhobuild/runpool/v2/internal/controller/account"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// begun is a controller that serves the sets of a configuration by the parts of the product, until
// leave or kill.
type begun struct {
	*servings
	s        *stand
	file     string        // of the credential named token
	caches   bool          // each job of the repository gets a cache volume
	beside   string        // another repository, whose jobs get none, or empty
	missing  sync.Map      // the profiles that have no image
	halt     chan struct{} // is closed for the pool to stop in order
	inside   context.Context
	stop     context.CancelFunc // of the inside
	settle   context.CancelFunc // of who keeps the sets
	keeper   sync.WaitGroup
	machines sync.WaitGroup
	signs    sync.WaitGroup // who watches them, and who writes them
	stood    chan error     // what the watch says, which is a failure unless the test takes it
}

// sized is a profile whose runners take so many of the places of the machine.
func sized(name string, places int64, labels ...string) config.Profile {
	return config.Profile{Name: name, Shared: config.Shared{Labels: labels}, CPU: scalar.Processors(places), Memory: scalar.Size(places), JobTimeout: 8 * time.Hour}
}

// jobs says what the jobs of some profiles are made for, by the image, the uplink and the reach that
// the stand has.
func (s *stand) jobs(profiles ...config.Profile) *jobs {
	files := make([]config.Files, len(profiles))
	for i, p := range profiles {
		files[i] = s.files[p.Name]
	}
	return newJobs(jobParts{
		Store: s.store.Store, Engine: s.engine, Instance: "one", Isolation: config.None, Profiles: profiles, Files: files,
		Image: func(context.Context, runners.Image) (engine.Image, error) { return s.job.Image, nil },
		Reach: func(runners.Runner) (engine.Network, egress.Reach, error) { return s.job.Uplink, s.job.Reach, nil },
	})
}

// begin starts one on what the store has.
func (s *stand) begin(profiles ...config.Profile) *begun {
	s.Helper()
	accounts, file := accountsOf(s.T, s, simulator.Token)
	b := s.beginBy(accounts, profiles...)
	b.file = file
	return b
}

func (s *stand) beginBy(accounts *account.Accounts, profiles ...config.Profile) *begun {
	s.Helper()
	b := &begun{s: s, halt: make(chan struct{}), settle: func() {}, stood: make(chan error, 1)}
	image, beats := s.image, newBeats(s.store.Store, s.log)
	book := Book{Store: s.store.Store, Image: func(profile string) (runners.Image, bool) {
		_, none := b.missing.Load(profile)
		return image, !none
	}}
	jobs := s.jobs(profiles...)
	pool := runners.NewPool(runners.Shared{
		Book: book, Instance: "one", Passes: beats.counts, Log: beats.log, Whole: runners.Resources{NanoCPUs: s.room, MemoryBytes: s.room},
		Machine: Machine{Maker: s.maker, Instance: "one", Job: func(ctx context.Context, r runners.Runner) (capsule.Job, error) {
			job, err := jobs.For(ctx, r)
			if r.Size.MemoryBytes < capsule.Least().Memory { // It counts places, and is no size of a capsule.
				job.Limits = s.job.Limits
			}
			return job, err
		}},
	})
	b.inside, b.stop = context.WithCancel(s.Context())
	var err error
	b.servings, err = newServings(b.inside, servingParts{Book: book, Pool: pool, Jobs: jobs, Unfit: func(string) (bool, error) { return true, nil }, Accounts: accounts, Profiles: profiles, Beats: beats, Log: beats.log})
	s.must(err)
	b.signs.Go(func() {
		if err := beats.Watch(b.inside); err != nil {
			b.stood <- err
		}
	})
	b.machines.Go(func() {
		if err := pool.Run(b.inside, b.halt); err != nil {
			s.Error(err)
		}
	})
	pool.Admit(true)
	return b
}

// keep has the sets of the configuration kept at its repositories.
func (b *begun) keep() *begun {
	b.s.Helper()
	var entries []scalesets.Entry
	for _, name := range []string{b.beside, repository} {
		if name == "" {
			continue
		}
		at, err := address.Parse("https://github.com/" + name)
		b.s.must(err)
		entry := scalesets.Entry{Address: at, Credential: "token", CacheVolume: b.caches && name == repository}
		for _, p := range b.Profiles {
			entry.Profiles = append(entry.Profiles, scalesets.Profile{Name: p.Name, Labels: p.Labels})
		}
		entries = append(entries, entry)
	}
	k := scalesets.New(scalesets.Parts{Entries: entries, Architecture: labels.X64, GitHub: Targets{b.Accounts}.At,
		Hold: b.Accounts.Hold, Book: SetBook{b.Book.Store}, Pool: b, Log: b.Log,
		Passed: b.Beats.begins(state.LoopSessions, "the keeper of the scale sets").passed})
	var ctx context.Context
	ctx, b.settle = context.WithCancel(b.s.Context())
	b.keeper.Go(func() { k.Keep(ctx) })
	return b
}

// leave stops it in the order of the program, and gives how long the sessions took. What the pool was
// writing down as it stops still goes to the store, so the inside ends after it.
func (b *begun) leave() time.Duration {
	b.Pool.Admit(false)
	b.settle()
	b.keeper.Wait()
	began := time.Now()
	b.Leave(b.inside)
	took := time.Since(began)
	close(b.halt)
	b.machines.Wait()
	b.kill()
	return took
}

// kill ends it, and nothing else.
func (b *begun) kill() {
	b.settle()
	b.stop()
	b.keeper.Wait()
	b.machines.Wait()
	b.many.Wait()
	b.signs.Wait()
	select {
	case err := <-b.stood:
		b.s.Error(err)
	default:
	}
	b.Accounts.Close()
	b.s.store = b.s.store.Restart()
}

// serving is a new set that GitHub has, by the row that a keeper of the sets tells of it.
func (s *stand) serving(name string) scalesets.Row { return s.served(s.set(name)) }

func (s *stand) served(of set) scalesets.Row {
	s.Helper()
	s.must(SetBook{s.store.Store}.MarkScaleSetServing(s.Context(), of.id, int(of.githubID)))
	r := rowOf(of, "token")
	r.ID, r.Profile, r.State = of.id, of.name, scalesets.Serving
	return r
}

// sessions are the sets that have one at GitHub.
func (s *stand) sessions() (names []string) {
	for _, breach := range s.github.Quiet() {
		if breach.Rule == simulator.SessionLeft {
			names = append(names, breach.Of)
		}
	}
	slices.Sort(names)
	return names
}

// until lets the clock go on until something is so, for ten minutes at the most.
func (s *stand) until(what string, is func() bool) {
	s.Helper()
	for range 600 {
		if is() {
			return
		}
		s.pass(time.Second)
	}
	s.Fatalf("after ten minutes it is not so that %s", what)
}

// runs queues a job that asks for some labels.
func (s *stand) runs(lasts time.Duration, labels ...string) simulator.Run {
	return s.github.Queue(simulator.Job{Repository: repository, Labels: labels, Lasts: lasts})
}

func (s *stand) succeeded(run simulator.Run) bool {
	return s.github.Job(run).Result == simulator.Succeeded
}

// TestTheFirstMessageFindsItsSet: the opening of its session says the job that a new set has, and
// nothing else tells of it.
func TestTheFirstMessageFindsItsSet(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b := s.begin(sized("linux", 1))
		of := s.set("linux")
		run := s.queue(of, time.Minute)
		r := s.served(of)
		if b.Serve(r) {
			s.Error("it has a session at once")
		}
		s.pass(3 * time.Minute)
		if !b.Serve(r) || !s.succeeded(run) {
			s.Errorf("it is open: %t, and its job is %+v", b.Serve(r), s.github.Job(run))
		}
		b.leave()
		s.quiet()
	})
}

// TestAClosedSetLeadsItsRunnersFirst: its session tells GitHub that there is no room while the job
// goes on, and is closed after it. Served again meanwhile, it goes on by the same session. The row of
// one that retires has no credential until somebody has asked GitHub by it.
func TestAClosedSetLeadsItsRunnersFirst(t *testing.T) {
	t.Parallel()
	for name, again := range map[string]bool{"for good": false, "and serves again": true} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				b, r := s.begin(sized("linux", 1)), s.serving("linux")
				b.Serve(r)
				s.pass(time.Second)
				first := s.runs(time.Hour, "linux")
				s.pass(10 * time.Minute)
				retires := r
				retires.Credential = ""
				b.Close(retires)
				next := s.runs(time.Minute, "linux")
				for range 40 {
					if b.Close(retires) || len(s.sessions()) != 1 {
						s.Fatalf("with a job it has the sessions %v", s.sessions())
					}
					s.pass(time.Minute)
				}
				if again {
					if !b.Serve(r) {
						s.Error("it has a session, and says that it has none")
					}
					s.pass(20 * time.Minute)
					if !s.succeeded(next) || s.calls(simulator.Open) != 1 {
						s.Errorf("the next job is %+v, after %d openings", s.github.Job(next), s.calls(simulator.Open))
					}
					b.leave()
					s.quiet()
					return
				}
				for i := 0; !b.Close(retires); i++ {
					if i > 20 {
						s.Fatal("it is not over")
					}
					s.pass(time.Minute)
				}
				if ran := s.github.Job(next); !s.succeeded(first) || !ran.Started.IsZero() || len(s.sessions()) != 0 {
					s.Errorf("its job is %+v, the next one %+v, and the sessions %v", s.github.Job(first), ran, s.sessions())
				}
				s.pass(time.Hour)
				if !b.Close(retires) || s.calls(simulator.Open) != 1 {
					s.Errorf("once it was over it opened a session: %d", s.calls(simulator.Open))
				}
				b.leave()
				s.quiet()
			})
		})
	}
}

// TestASetIsClosedWhileItsProfileHasNoImage, and serves once there is one. GitHub hears meanwhile
// that there is no room, or it would give the set a job and take it back. The row has the name of the
// profile in other capitals than the configuration has now.
func TestASetIsClosedWhileItsProfileHasNoImage(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, r, other := s.begin(sized("Linux", 1), sized("java", 1)), s.serving("linux"), s.serving("java")
		b.missing.Store("Linux", true)
		first, beside := s.runs(time.Minute, "linux"), s.runs(time.Minute, "java")
		for range 20 {
			if b.Serve(r) {
				s.Fatal("it takes jobs with no image")
			}
			b.Serve(other)
			s.pass(time.Minute)
		}
		if job := s.github.Job(first); !job.Assigned.IsZero() || !s.succeeded(beside) || len(s.sessions()) != 2 {
			s.Errorf("its job is %+v, that of the other %+v, and the sessions %v", job, s.github.Job(beside), s.sessions())
		}
		b.missing.Delete("Linux")
		s.pass(2 * time.Minute)
		if job := s.github.Job(first); !job.Assigned.IsZero() {
			s.Errorf("with an image, and before it is served again, its job is %+v", job)
		}
		if !b.Serve(r) {
			s.Error("with an image it takes no jobs")
		}
		s.pass(3 * time.Minute)
		if !s.succeeded(first) {
			s.Errorf("with an image its job is %+v", s.github.Job(first))
		}
		b.missing.Store("Linux", true)
		b.Serve(r)
		s.pass(0)
		last := s.runs(time.Minute, "linux")
		s.pass(10 * time.Minute)
		if job := s.github.Job(last); !job.Assigned.IsZero() {
			s.Errorf("once somebody removed the image its job is %+v", job)
		}
		b.leave()
		s.quiet(simulator.JobWaits)
	})
}
