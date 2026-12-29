// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller/account"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
)

// leaves is how long a stop waits for the sessions. A listen.Loop takes 15 seconds at the most, and
// three more while other calls of its client wait for one token.
const leaves = 20 * time.Second

var errUnleft = errors.New("its session was not closed in the time of the stop")

// servingParts is what the scale sets of one machine are served with.
type servingParts struct {
	// Book is the one of the pool. By its Image a profile, by its name in the configuration, has an image
	// in which its next runner begins, or none.
	Book Book
	Pool *runners.Pool
	Jobs *jobs // of the machine of that pool
	// Unfit says why no job works with what a profile gives to it, by its name in the configuration, or
	// that this is not known yet.
	Unfit    func(profile string) (known bool, why error)
	Accounts *account.Accounts
	Profiles []config.Profile
	Beats    *beats // each listener is in it for as long as he listens
	Log      *slog.Logger
}

// servings is the scalesets.Pool of this machine: each set has its row in the pool of the runners,
// and a session of its own by which it is heard.
type servings struct {
	servingParts
	profiles map[string]config.Profile // by their names as labels.Fold gives them

	// inside is the context of all that goes on beside the calls, and end ends it.
	inside context.Context
	end    context.CancelCauseFunc
	many   sync.WaitGroup

	contacts trouble // to write down how the sessions go
	refused  trouble // to write down which profiles take no job here

	// mu is held over no call to GitHub nor to the store, and over no line of the log, so a set that
	// hangs on one of them holds no other.
	mu   sync.Mutex
	sets map[int64]*serving
	left bool
}

// serving is one scale set. All of it but its id is of whoever has the lock.
type serving struct {
	id  int64
	row scalesets.Row // as it was told last, by the last credential that was known
	// over says that nobody has to hear the set any more: it is closed, and no runner of it is left.
	over    bool
	hearing *hearing // who listens to it now, or nil
	unfit   string   // why its profile takes no job here, as it was logged last
	writes  bool     // somebody writes that down
}

var _ scalesets.Pool = (*servings)(nil)

// heard says whether a set has a session that stays. The lock is held.
func (one *serving) heard() bool {
	h := one.hearing
	return h != nil && h.open && !h.stopped
}

// newServings takes up the sets that the last controller left. The pool has each of them closed from
// here on, with its number and its failures, so it comes before runners.Pool.Run: nobody would lead
// the runners of a set that comes later. When ctx ends, everything stays as it is.
func newServings(ctx context.Context, p servingParts) (*servings, error) {
	before, err := p.Book.Served(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the scale sets that the last controller left: %w", err)
	}
	s := &servings{servingParts: p, profiles: map[string]config.Profile{}, sets: map[int64]*serving{}}
	s.inside, s.end = context.WithCancelCause(ctx)
	for _, one := range p.Profiles {
		s.profiles[labels.Fold(one.Name)] = one
	}
	for _, one := range before {
		now := s.served(one.ScaleSetID, one.Profile, true)
		now.Said, now.Last = one.Said, one.Last
		if err := p.Pool.Serve(now); err != nil {
			continue // It is said when the set is served, and nobody may want this one any more.
		}
	}
	return s, nil
}

// served is a set as its profile is in the configuration, by the name that it has there: the row may
// have it in other capitals. One that left the configuration has no size.
func (s *servings) served(id int64, profile string, closed bool) runners.Served {
	of, configured := s.profiles[labels.Fold(profile)]
	if configured {
		profile = of.Name
	}
	return runners.Served{
		ScaleSetID: id, Profile: profile, Closed: closed, Lasts: of.JobTimeout, Size: sizeOf(of),
		GitHub: func() (runners.GitHub, *runners.Hold) { return s.access(id) },
	}
}

// sizeOf is what a runner of a profile takes of the machine.
func sizeOf(p config.Profile) runners.Resources {
	return runners.Resources{NanoCPUs: int64(p.CPU), MemoryBytes: int64(p.Memory), SwapBytes: int64(p.Swap)}
}

// Serve lets a set take jobs, and has it heard. A set whose profile has no image stays closed until a
// call that finds one, and its session announces zero meanwhile. So does one whose row says that it is
// closed, and one whose profile has a wrong file, until a controller reads that one right, or one with
// which no job works.
//
// It says whether the set takes jobs now. One that has a session and can start no runner does not take
// the place of the set of before, which goes on with the jobs of the labels that both have.
func (s *servings) Serve(r scalesets.Row) (open bool) {
	profile, configured := s.profiles[labels.Fold(r.Profile)]
	open, news := s.serve(r, configured && s.Book.HasImage(profile.Name))
	if news != nil {
		s.Log.Warn("a scale set takes no jobs", "scaleSet", r.Name, "error", news)
	}
	return open
}

// serve is Serve of a set whose profile has an image or not. It also gives why that profile takes no
// job here, when nobody was told yet.
func (s *servings) serve(r scalesets.Row, image bool) (open bool, news error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.left {
		return false, nil
	}
	// The credential comes first, since the pool may ask for it at once, and so does what its jobs get.
	// The listener comes last: what it hears of a set that the pool does not have is lost.
	one := s.of(r)
	s.Jobs.Cache(r.ID, r.CacheVolume)
	wrong := s.Jobs.Wrong(r.Profile)
	now := s.served(r.ID, r.Profile, r.Closed || !image || wrong != nil)
	known, unfit := true, errors.Join(s.Pool.Serve(now), wrong)
	if unfit == nil {
		known, unfit = s.Unfit(now.Profile)
	}
	one.over = false
	s.adjust(one)
	if open = one.heard() && !now.Closed && unfit == nil; known {
		news = s.judge(one, unfit)
	}
	return open, news
}

// Close lets a set take no more jobs, and says whether nothing of it is left here. Its session stays
// until its runners are over: by it alone GitHub is told that there is no room, and it would give the
// set jobs up to the last number for as long as it has the set. So one with runners that was never
// served here is heard too, once somebody knows by which credential.
//
// With no runner left nothing waits for GitHub, whether it has the set, refuses the credential or was
// never asked: whoever retires the set has it deleted there next.
func (s *servings) Close(r scalesets.Row) (over bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.left {
		return false
	}
	one := s.of(r)
	one.over = s.Pool.Close(r.ID)
	s.adjust(one)
	return one.over && one.hearing == nil
}

// Leave closes every session at once and waits for all. When their time is over it ends the others
// as they are. Nothing of the sets goes on here after it, and nobody serves nor closes one. So a log that
// hangs holds it for longer: whoever writes a line goes on until it is written.
func (s *servings) Leave(ctx context.Context) {
	ctx, enough := context.WithTimeout(ctx, leaves)
	defer enough()
	var all []*hearing
	s.mu.Lock()
	s.left = true
	for _, one := range s.sets {
		if one.hearing != nil {
			all = append(all, one.hearing)
		}
		s.adjust(one)
	}
	s.mu.Unlock()
	for _, h := range all {
		select {
		case <-h.over:
		case <-ctx.Done():
		}
	}
	s.end(errUnleft)
	s.many.Wait()
	for _, h := range all {
		s.unleft(h)
	}
}

// of gives a set as it is told now. A row with no credential takes none away that is known, and the
// address goes with the credential that reaches it. The lock is held.
func (s *servings) of(r scalesets.Row) *serving {
	one := s.sets[r.ID]
	if one == nil {
		one = &serving{id: r.ID}
		s.sets[r.ID] = one
	}
	if r.Credential == "" && one.row.Credential != "" {
		r.Credential, r.Target.URL = one.row.Credential, one.row.Target.URL
	}
	one.row = r
	return one
}

// adjust has a set heard for as long as it needs that. A session that works goes on by the credential
// and the address that opened it. Without one, a listener goes who has not those that the set has now,
// since his credential may rest for an hour. The next one begins once he has gone, or both would have
// the one session. The lock is held.
func (s *servings) adjust(one *serving) {
	r := one.row
	// GitHub gives no jobs to a set that failed: it does not have it, or nobody ever announced room.
	needs := !s.left && !one.over && r.Credential != "" && r.GitHubID != 0 && r.State != scalesets.Failed
	by := asker{s.Accounts, r.Credential, r.Target.URL}
	switch h := one.hearing; {
	case h != nil:
		if !needs || h.by != by && !h.open {
			h.leave()
		}
	case needs && s.inside.Err() == nil:
		h = &hearing{name: r.Name, githubID: r.GitHubID, by: by, stop: make(chan struct{}), over: make(chan struct{})}
		one.hearing = h
		s.many.Go(func() { s.hear(one, h) })
	}
}

// access is who asks GitHub about a set and the pause of the same credential, for runners.Access.
func (s *servings) access(id int64) (runners.GitHub, *runners.Hold) {
	s.mu.Lock()
	defer s.mu.Unlock()
	one := s.sets[id]
	if one == nil || one.row.Credential == "" {
		return nil, nil
	}
	return GitHub{Accounts: s.Accounts, Row: one.row}, s.Accounts.Hold(one.row.Credential)
}

// tells logs once that the store refuses something, until it takes that again. A stop that cut the
// call says nothing of the store, which gives the cause of the stop when it knows it.
func (s *servings) tells(of *trouble, what string, err error) {
	if err == nil || !errors.Is(err, context.Canceled) && !errors.Is(err, context.Cause(s.inside)) {
		of.tell(s.Log, what, err)
	}
}
