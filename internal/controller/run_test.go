// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"io"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller/imagebook"
	"github.com/rhobuild/runpool/v2/internal/disk"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/isolation"
	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// java is the image of the jobs, in a registry that opens to a login alone.
const java = "ghcr.io/acme/java:21"

// program is a controller on the stand, whole and by Run alone.
type program struct {
	s     *stand
	stop  chan struct{}
	kill  context.CancelFunc
	ended chan error
	gone  bool // it ended by itself, as whoever watches it saw
}

// asked is a configuration with one repository and one profile, and all that it names.
func (s *stand) asked() *config.File {
	s.Helper()
	folder := s.TempDir()
	token, password := filepath.Join(folder, "token"), filepath.Join(folder, "password")
	put(s.T, token, simulator.Token)
	put(s.T, password, "open")
	at, err := address.Parse("https://github.com/" + repository)
	s.must(err)
	p := whole("linux", "jvm")
	p.Image, p.ImageCredential = java, "registry"
	s.engine.Publish(java, engine.Image{Architecture: "amd64", User: "runner", Folder: "/home/runner"},
		map[string]enginetest.Program{protocol.HelperPath: s.helper}, &engine.Login{Registry: "ghcr.io", User: secret.Hide("acme"), Password: secret.Hide("open")})
	return &config.File{
		Isolation: config.None, Reserve: config.Reserve{CPU: 1e9, Memory: 2 << 30, FreeDisk: 20 << 30}, Profiles: []config.Profile{p},
		Targets: []config.Target{{URLs: []address.Address{at}, Credential: "token", Profiles: []string{"linux"}}},
		Credentials: []config.Credential{
			{Name: "token", GitHubTokenFile: token, UnsafeFilePermissions: true},
			{Name: "registry", Registry: config.Registry{Username: "acme", PasswordFile: password}, UnsafeFilePermissions: true},
		},
		History: config.History{MaxAge: 30 * day},
	}
}

// parts are those of a machine that has room, one network and nothing against it.
func (s *stand) parts(f *config.File) Parts {
	s.engine.Inside(engine.Self{Image: engine.Image{ID: s.maker.Image}, OnMachine: true, Returns: true})
	files := make([]config.Files, len(f.Profiles))
	for i, p := range f.Profiles {
		files[i] = s.files[p.Name]
	}
	return Parts{
		File: f, Files: files, Engine: s.engine, Folder: inDir, Root: s.maker.Files, Via: s, Log: s.log,
		Open:  func(context.Context) (*state.Store, error) { return s.store.Store, nil },
		Proc:  fstest.MapFS{"meminfo": {Data: []byte("SwapTotal:       0 kB\n")}},
		Disks: func(context.Context) ([]disk.Space, error) { return []disk.Space{space(50*gib, root, inDir)}, nil },
		Networks: func(context.Context) (hostnet.Networks, error) {
			return hostnet.Networks{Own: here, Others: []netip.Prefix{lan}}, nil
		},
		News: func(ctx context.Context, changed func()) error { changed(); <-ctx.Done(); return nil },
		Take: func(context.Context, string) (io.Closer, error) { return named(func() {}), nil },
		Check: func(context.Context, capsule.Maker, isolation.Asked) (v isolation.Verdict, err error) {
			return v, nil
		},
	}
}

func (s *stand) run(p Parts) *program {
	ctx, kill := context.WithCancel(s.Context())
	one := &program{s: s, stop: make(chan struct{}), kill: kill, ended: make(chan error, 1)}
	go func() { one.ended <- Run(ctx, one.stop, p) }()
	synctest.Wait()
	return one
}

// leaves stops it in order, and gives how long that took: whoever stops it ends it after a while. The
// store is that of the next one.
func (p *program) leaves() (took time.Duration) {
	p.s.Helper()
	began := time.Now()
	close(p.stop)
	select {
	case err := <-p.ended:
		if err != nil {
			p.s.Errorf("it stopped with: %v", err)
		}
	case <-time.After(36 * time.Second):
	}
	if took = time.Since(began); took > 35*time.Second {
		p.s.Errorf("it goes on %s after the stop", took)
	}
	p.dies()
	return took
}

// ends waits for an end that nobody asked for, and gives why it came.
func (p *program) ends(within time.Duration) (err error) {
	p.s.Helper()
	select {
	case err = <-p.ended:
	case <-time.After(within):
		p.s.Errorf("it goes on after %s", within)
	}
	return err
}

// dies is a kill.
func (p *program) dies() {
	p.kill()
	synctest.Wait()
	p.s.store = p.s.store.Restart()
}

// admitted is what the state says of the machine.
func (s *stand) admitted() state.Admission {
	s.Helper()
	return s.host().Admission
}

// TestAJobFromItsArrivalToItsEnd, on a machine that has nothing yet: its image is pulled and checked,
// its scale set made, and nothing is left when the controller has stopped.
func TestAJobFromItsArrivalToItsEnd(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		p := s.run(s.parts(s.asked()))
		run := s.runs(time.Minute, "jvm")
		s.pass(2 * time.Minute)
		if !s.succeeded(run) || s.admitted().State != state.AdmissionOpen {
			s.Fatalf("its job is %+v, the machine is %+v, and the log says\n%s", s.github.Job(run), s.admitted(), s.logged())
		}
		s.pass(3 * time.Minute)
		s.must(s.store.View(s.Context(), func(v *state.View) error {
			host, err := v.Host()
			if host.Engine.Version != enginetest.Machine().Version || host.Engine.Capacity.MemoryBytes == 0 {
				s.Errorf("the state says of the engine %+v", host.Engine)
			}
			return err
		}))
		for _, loop := range []state.LoopName{state.LoopSessions, state.LoopCount, state.LoopDisk, state.LoopNetwork, state.LoopRunner} {
			if one := s.sign(loop); time.Since(one.LastHeartbeatAt) > 2*time.Minute || one.Error != "" {
				s.Errorf("the sign of a loop is %+v", one)
			}
		}
		p.leaves()
		s.quiet()
		for _, line := range slices.DeleteFunc(strings.Split(s.logged(), "\n"), func(line string) bool {
			return !strings.Contains(line, "level=WARN")
		}) {
			s.Error(line)
		}
	})
}

// TestASetServesOnceItsImageIsHere, and not a minute later: whoever keeps the sets hears of it. The
// registry refuses the first password of the file, and takes the one that comes in its place.
func TestASetServesOnceItsImageIsHere(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		f := s.asked()
		password := f.Credentials[1].Registry.PasswordFile
		put(s.T, password, "another")
		p := s.run(s.parts(f))
		run := s.runs(time.Minute, "linux")
		s.pass(20 * time.Second)
		put(s.T, password, "open")
		s.pass(39 * time.Second)
		if s.github.Job(run).Started.IsZero() {
			s.Errorf("its job is %+v, and the log says\n%s", s.github.Job(run), s.logged())
		}
		p.leaves()
	})
}

// TestADiskThatGetsLowEndsAPull, which would fill it, and the state says so. So does one that gives no
// measure. That of the volumes ends none.
func TestADiskThatGetsLowEndsAPull(t *testing.T) {
	t.Parallel()
	images, volumes := space(50*gib, root), space(50*gib, inDir)
	for name, c := range map[string]struct {
		all  []disk.Space
		err  error
		code string
	}{
		"that of the images gets low":         {[]disk.Space{space(10*gib, root), volumes}, nil, "disk_low"},
		"that of the images gives no measure": {[]disk.Space{volumes}, errUnread, "disk_low"},
		"that of the volumes gets low":        {[]disk.Space{images, space(10*gib, inDir)}, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.engine.Break(enginetest.Pull, enginetest.Never())
				parts := s.parts(s.asked())
				parts.Disks = gives(nil, images, volumes)
				begin := answersOf(disksOf, c.all, c.err)(s, &parts)
				p := s.run(parts)
				s.pass(time.Minute)
				begin()
				s.pass(3 * time.Minute)
				rows, err := imagebook.Book{Store: s.store.Store}.Images(s.Context())
				s.must(err)
				if !slices.ContainsFunc(rows, func(r runnerimage.Row) bool { return r.Reference == java && r.Code == c.code }) {
					s.Errorf("the images are %+v, want the code %q", rows, c.code)
				}
				p.leaves()
			})
		})
	}
}

// TestAnImageThatDoesNotServeGetsNoJob, and the state says that it is the fault of the image.
func TestAnImageThatDoesNotServeGetsNoJob(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.refuses = lacking
		p := s.run(s.parts(s.asked()))
		run := s.runs(time.Minute, "linux")
		s.pass(5 * time.Minute)
		rows, err := imagebook.Book{Store: s.store.Store}.Images(s.Context())
		s.must(err)
		refused := slices.ContainsFunc(rows, func(r runnerimage.Row) bool { return r.Reference == java && r.Code == "image_refused" })
		if !refused || !s.github.Job(run).Assigned.IsZero() {
			s.Errorf("the images are %+v, and its job is %+v", rows, s.github.Job(run))
		}
		p.leaves()
	})
}

// TestASlowTryIsNoFaultOfItsImage: a check of an image has all the time that a runner has to be ready.
func TestASlowTryIsNoFaultOfItsImage(t *testing.T) {
	play(t, nil, func(s *stand) {
		s.slow = 150*time.Second + protocol.TryTime
		p := s.run(s.parts(s.asked()))
		s.pass(7 * time.Minute)
		rows, err := imagebook.Book{Store: s.store.Store}.Images(s.Context())
		s.must(err)
		if !slices.ContainsFunc(rows, func(r runnerimage.Row) bool { return r.Reference == java && r.State == runnerimage.Current }) {
			s.Errorf("the images are %+v, and the log says\n%s", rows, s.logged())
		}
		p.leaves()
	})
}

// TestEachFieldChangesWhatServeDoes: those that no job has by itself. What the file asked for before a
// change does not show. Target.UnsafePublicRepositories shows at a public repository alone, as in
// TestNoJobOfAStrangerBegins. Nothing reads CacheVolumes yet, and Log and Warnings are for whoever starts
// the controller.
func TestEachFieldChangesWhatServeDoes(t *testing.T) {
	t.Parallel()
	var other simulator.Run // a job of the profile that the target does not name
	closed := func(s *stand) bool {
		return slices.ContainsFunc(s.sets(), func(r scalesets.Row) bool { return r.ErrorInfo.Code == configInvalid })
	}
	cached := func(s *stand) bool {
		return slices.ContainsFunc(s.engine.Left(), func(o engine.Object) bool { return o.Owner.Part == engine.PartCache })
	}
	// reaches is what the gateway of its job goes by.
	reaches := func(s *stand) (r egress.Reach) {
		for _, one := range s.engine.Left() {
			if one.Kind == engine.KindNetwork && one.Owner.Runner != "" {
				r = s.gateways.Of(one.Range).Reach
			}
		}
		return r
	}
	elsewhere := func(s *stand) bool {
		return slices.ContainsFunc(s.github.Calls(), func(c simulator.Call) bool { return c.Address == "acme/other" })
	}
	for name, tc := range map[string]struct {
		change func(f *config.File)
		shows  func(s *stand) bool
	}{
		"Reserve.CPU":    {func(f *config.File) { f.Reserve.CPU = 7e9 }, closed},
		"Reserve.Memory": {func(f *config.File) { f.Reserve.Memory = 30 * gib }, closed},
		"Reserve.Swap":   {func(f *config.File) { f.Reserve.Swap = 4 * gib }, closed},
		"Reserve.FreeDisk": {func(f *config.File) { f.Reserve.FreeDisk = 60 * gib }, func(s *stand) bool {
			return s.admitted().Code == diskLow && s.engine.Calls(enginetest.Pull) == 0 // An image takes room too.
		}},
		"Network.DenyCIDRs": {func(f *config.File) { f.Network.DenyCIDRs = []netip.Prefix{depot} },
			func(s *stand) bool { return slices.Contains(reaches(s).Denied, depot) }},
		"Network.UnsafePrivateNetworks": {func(f *config.File) { f.Network.UnsafePrivateNetworks = true },
			func(s *stand) bool { return reaches(s).Allows(lan.Addr().Next()) }},
		"Profile.AllowPrivateCIDRs": {func(f *config.File) { f.Profiles[0].AllowPrivateCIDRs = []netip.Prefix{lan} },
			func(s *stand) bool { return slices.Contains(reaches(s).Allowed, lan) }},
		"Target.URLs": {func(f *config.File) {
			f.Targets[0].URLs = append(f.Targets[0].URLs, address.Address{Scope: address.Repository, Host: "github.com", Owner: "acme", Repository: "other", URL: "https://github.com/acme/other"})
		}, elsewhere},
		"Target.RunnerGroup": {func(f *config.File) {
			f.Targets[0].URLs = []address.Address{{Scope: address.Organization, Host: "github.com", Owner: "acme", URL: "https://github.com/acme"}}
			f.Targets[0].RunnerGroup = "builders"
		}, func(s *stand) bool {
			return slices.ContainsFunc(s.sets(), func(r scalesets.Row) bool { return r.RunnerGroup.Name == "builders" && r.State == scalesets.Serving })
		}},
		"Target.CacheVolume": {func(f *config.File) { f.Targets[0].CacheVolume = true }, cached},
		// The other profile names no image, so its job runs in that of the release.
		"Target.Profiles": {func(f *config.File) { f.Targets[0].Profiles = append(f.Targets[0].Profiles, "other") }, func(s *stand) bool {
			return !s.github.Job(other).Started.IsZero()
		}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, changes := range []bool{false, true} {
				play(t, nil, func(s *stand) {
					s.guided()
					f := s.asked()
					f.Profiles = append(f.Profiles, whole("other"))
					f.Profiles[0].Swap = gib
					if changes {
						tc.change(f)
					}
					s.github.Group("acme", simulator.RunnerGroup{Name: "builders"})
					parts := s.parts(f)
					parts.Proc = fstest.MapFS{"meminfo": {Data: []byte("SwapTotal: 4194304 kB\n")}}
					parts.Image = s.engine.Publish("ghcr.io/actions/runner:2", engine.Image{Architecture: "amd64", User: "runner", Folder: "/home/runner"},
						map[string]enginetest.Program{protocol.HelperPath: s.helper}, nil)
					p := s.run(parts)
					s.runs(time.Hour, "linux")
					other = s.runs(time.Hour, "other")
					if s.pass(time.Minute); tc.shows(s) != changes {
						s.Errorf("with the change: %t, and it shows: %t. The log says\n%s", changes, !changes, s.logged())
					}
					p.leaves()
				})
			}
		})
	}
}
