// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// mark is what a job prints, and no word of the controller may have.
const mark = "a-mark-of-the-job"

// stage is a machine of the fake engine with the image of a controller and that of a job.
type stage struct {
	*enginetest.Engine
	maker Maker
	job   Job

	mu      sync.Mutex
	asked   []string // the versions with which a credential was asked
	busy    int
	trouble []string
}

// play puts a stage in a bubble of its own. guide and inside are what the gateway and the
// helper of the capsule do; one that is nil does what it should.
func play(t *testing.T, guide, inside enginetest.Program, body func(t *testing.T, s *stage)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		machine := enginetest.Machine()
		machine.Outlives = true
		s := &stage{Engine: enginetest.New(t, machine)}
		if guide == nil {
			guide = goodGateway
		}
		if inside == nil {
			inside = goodCapsule
		}
		own := s.Add(engine.Image{Architecture: machine.Architecture}, map[string]enginetest.Program{"/runpool-helper": guide})
		job := engine.Image{Architecture: machine.Architecture, User: "runner", Folder: "/home/runner", Variables: []string{"PATH=/bin"}}
		job.ID = s.Add(job, map[string]enginetest.Program{protocol.HelperPath: inside})
		uplink, err := s.Uplink(t.Context(), "one")
		if err != nil {
			t.Fatal(err)
		}
		s.maker = Maker{Engine: s.Engine, Image: own, Files: image(), Architecture: machine.Architecture}
		s.job = Job{
			Instance: "one", Runner: "r1", Image: job, Wall: engine.WallNone, Uplink: uplink, Cache: "lane",
			Limits: engine.Limits{Processors: 2 * engine.Processor, Memory: 4 << 30, Swap: 1 << 30, Processes: 4096, Log: 10 << 20, Stop: 10 * time.Second, Parent: "one-r1"},
			Reach:  denies("10.7.7.0/24"),
		}
		if err := s.MakeVolume(t.Context(), "lane", engine.Owner{Instance: "one", Part: engine.PartCache}); err != nil {
			t.Fatal(err)
		}
		body(t, s)
	})
}

// denies is a reach of every kind of range, with the one that it denies.
func denies(one string) egress.Reach {
	of := func(text string) []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix(text)} }
	return egress.Reach{Denied: of(one), Allowed: of("10.7.0.0/16"), Closed: of("10.0.0.0/8")}
}

// image is what the controller's own image holds for a capsule.
func image() fs.FS {
	return fstest.MapFS{
		"runpool-helper":               {Data: []byte("the helper"), Mode: 0o777},
		"runpool-tools":                {Mode: fs.ModeDir | 0o777},
		"runpool-tools/xtables":        {Data: []byte("the program"), Mode: 0o775},
		"runpool-tools/iptables":       {Data: []byte("xtables"), Mode: fs.ModeSymlink | 0o777},
		"runpool-tools/licences":       {Mode: fs.ModeDir | 0o755},
		"runpool-tools/licences/a.txt": {Data: []byte("a licence"), Mode: 0o664},
	}
}

func goodGateway(ctx context.Context, p enginetest.Process) int {
	line, err := bufio.NewReader(p.In).ReadBytes('\n')
	if err != nil {
		return 1
	}
	if _, err := gateway.DecodePolicy(line); err != nil {
		return protocol.OtherForm
	}
	if protocol.Say(p.Out, protocol.Word{Word: protocol.Ready, Policy: gateway.PolicyVersion}) != nil {
		return 1
	}
	<-ctx.Done()
	return 0
}

// goodCapsule runs the job that its credential names: "CODE after DURATION".
func goodCapsule(ctx context.Context, p enginetest.Process) int {
	text, err := fs.ReadFile(p.Files, strings.TrimPrefix(protocol.Path, "/"))
	if err != nil {
		return 1
	}
	if _, err := protocol.Decode(text); err != nil {
		return 2
	}
	if protocol.Say(p.Out, protocol.Word{Word: protocol.Ready, Runner: "2.339.1"}) != nil {
		return 1
	}
	line, err := bufio.NewReader(p.In).ReadString('\n')
	var code int
	var lasts string
	if _, failed := fmt.Sscanf(line, "%d after %s", &code, &lasts); err != nil || failed != nil {
		return protocol.NoRunner
	}
	long, err := time.ParseDuration(lasts)
	if err != nil {
		return protocol.NoRunner
	}
	for _, said := range []string{
		`{"word":"busy","why":"` + mark + `"}`, mark, `{"word":"failed","why":"` + mark + `"}`, `{"word":"` + mark + `"}`,
		strings.Repeat(mark, protocol.MaxLine), // which is more than anybody reads
	} {
		if _, err := fmt.Fprintln(p.Out, said); err != nil {
			return 1
		}
	}
	select {
	case <-time.After(long):
	case <-ctx.Done():
	}
	return code
}

// ask gives one credential, and keeps for which version of the runner.
func (s *stage) ask(credential string) Credential {
	return func(_ context.Context, runner string) (secret.Text, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.asked = append(s.asked, runner)
		if credential == "" {
			return secret.Text{}, errors.New("GitHub gave none")
		}
		return secret.Hide(credential), nil
	}
}

func (s *stage) tell() Tell {
	return Tell{
		Busy: func() { s.mu.Lock(); defer s.mu.Unlock(); s.busy++ },
		Trouble: func(err error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.trouble = append(s.trouble, err.Error())
		},
	}
}

func (s *stage) run(t *testing.T, credential string) (engine.State, error) {
	t.Helper()
	defer synctest.Wait() // What it tells may come after it.
	return s.maker.Run(t.Context(), s.job, s.ask(credential), s.tell())
}

// slow is an engine that takes its time. A container that it began to make comes also when
// nobody waits for it any more, and the answer to a line comes after what the line brings.
type slow struct{ *enginetest.Engine }

func (e slow) Create(ctx context.Context, c engine.Container) (id string, err error) {
	made := make(chan struct{})
	go func() {
		defer close(made)
		<-time.After(8 * time.Second)
		id, err = e.Engine.Create(context.WithoutCancel(ctx), c) //nolint:forbidigo // an engine goes on when nobody waits
	}()
	select {
	case <-made:
		return id, err
	case <-ctx.Done():
		return "", context.Cause(ctx)
	}
}

func (e slow) Input(ctx context.Context, id, line string) error {
	<-time.After(time.Second)
	defer func() { <-time.After(5 * time.Second) }()
	return e.Engine.Input(ctx, id, line)
}

func (e slow) Remove(ctx context.Context, o engine.Object) error {
	<-time.After(2 * time.Second)
	return e.Engine.Remove(ctx, o)
}

// partly is an engine that cannot read one of the things of an instance.
type partly struct{ *enginetest.Engine }

var errPart = errors.New("one of them cannot be read")

func (e partly) Owned(ctx context.Context, of engine.Owner) ([]engine.Object, error) {
	all, err := e.Engine.Owned(ctx, of)
	return all, errors.Join(err, errPart)
}

// deaf is an engine that has no answer to some of the questions of what there is.
type deaf struct {
	*enginetest.Engine
	to func(of engine.Owner) bool
}

func (e deaf) Owned(ctx context.Context, of engine.Owner) ([]engine.Object, error) {
	if e.to(of) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return e.Engine.Owned(ctx, of)
}

// ofAll is a question that a container of any runner takes part in, and hangs with it.
func ofAll(of engine.Owner) bool { return of.Runner == "" }

// clean removes what the runner has, and says what else there is than what outlives it or
// is of others.
func (s *stage) clean(t *testing.T, others ...string) {
	t.Helper()
	if err := s.maker.Remove(t.Context(), "one", "r1"); err != nil {
		t.Error(err)
	}
	for _, left := range s.Left() {
		if !slices.Contains([]engine.Part{engine.PartUplink, engine.PartCache}, left.Owner.Part) && !slices.Contains(others, left.Owner.Runner) {
			t.Errorf("the %s %s is left", left.Kind, left.Name)
		}
	}
}
