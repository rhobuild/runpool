// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"cmp"
	"context"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// again is how long what failed is left before it is asked once more.
const again = 5 * time.Second

// always is for how long a yes holds that only another word of its cause ends. So whoever says it
// says no before he looks once more, or jobs go on starting by what he found before.
const always time.Duration = math.MaxInt64

// cause is one of those that say whether this machine takes jobs.
type cause int

// They stand in the order in which the first that says no is shown, so the same causes always
// show the same, whichever spoke last. A disk that is low keeps the others from their work too.
const (
	causeDisk cause = iota
	causeNetworks
	causeIsolation
)

// Why no job starts, for a program that reads the state.
const (
	diskUnmeasured     = "disk_unmeasured"
	diskLow            = runnerimage.DiskLow
	networksUnread     = "networks_unread"
	isolationUnchecked = "isolation_unchecked"
	isolationFailed    = "isolation_failed"

	// These two are of no cause, and nothing is wrong.
	starting = "starting"
	stopping = "stopping"
)

// judges says whether a code, or none, is what somebody found of the machine. While it is one of the
// others nobody knows whether it takes jobs.
func judges(code string) bool {
	return code != starting && code != stopping && code != isolationUnchecked
}

var everyCause = [...]struct {
	codes  []string // of its noes, and the first is also that of a yes whose time is over
	unseen string   // what is so while it says nothing
}{
	causeDisk:      {[]string{diskUnmeasured, diskLow}, "the disks have not been measured"},
	causeNetworks:  {[]string{networksUnread}, "the networks of the machine have not been read"},
	causeIsolation: {[]string{isolationUnchecked, isolationFailed}, "the isolation of the jobs has not been checked"},
}

// word is what a cause says: why it keeps every job away or, with no code, until when it keeps none.
type word struct {
	code, text string
	asked      time.Time // when it asked what this answers, or zero for a no of the last controller
	until      time.Time
	former     bool // the last controller said it, and its cause has not spoken to this one
}

// admission judges whether the machine takes jobs. It does while nothing is against it: each cause
// has said yes to this controller, for a time that is not over, and no stop has begun.
//
// Who speaks waits for nothing: a no closes the pool at once, whatever the store does. Run alone
// writes, and opens the pool once the store has it.
type admission struct {
	store *state.Store
	admit func(open bool) // that of the pool, which begins closed
	// mended is told each time that one thing less keeps jobs away. It does not wait for all of them: a
	// machine takes no job before it was checked, and that check needs an image.
	mended func()
	log    *slog.Logger
	news   chan struct{} // Run has something to look at

	mu   sync.Mutex
	said [len(everyCause)]*word       // nil for one that has not spoken
	ends [len(everyCause)]*time.Timer // each has the judge look when the yes of its cause is over
	left bool                         // a stop has begun
	open bool                         // what the pool was told

	// These are of Run alone.
	recalled bool
	kept     state.Admission // what it wrote last, with no moment
	judged   bool            // it wrote that this controller knows whether the machine takes jobs
	told     []string        // the codes that it logged since the machine last took jobs
	refused  trouble
}

func newAdmission(store *state.Store, admit func(open bool), log *slog.Logger) *admission {
	a := &admission{store: store, admit: admit, mended: func() {}, log: log, news: make(chan struct{}, 1)}
	for c := range a.ends {
		a.ends[c] = time.AfterFunc(always, func() { a.change(func() {}) })
	}
	return a
}

// Yes says that a cause keeps no job away, as it answered to what was asked at that moment. It
// holds for some time from then, or whoever says it could stand still while jobs go on starting.
// The moment is one of time.Now, which no clock that is put right moves, and never a stored one.
func (a *admission) Yes(c cause, asked time.Time, holds time.Duration) {
	a.say(c, word{asked: asked, until: asked.Add(holds)})
}

// No says why a cause keeps every job away, by one of its codes and for a person. It is not a yes
// with something missing, so a mistake opens nothing.
func (a *admission) No(c cause, asked time.Time, code, text string) {
	a.say(c, word{asked: asked, code: cmp.Or(code, everyCause[c].codes[0]), text: text})
}

// say takes a word, but for one that comes after the answer to a newer question.
func (a *admission) say(c cause, one word) {
	a.change(func() {
		if last := a.said[c]; last != nil && one.asked.Before(last.asked) {
			return
		}
		before := len(a.against())
		a.said[c] = &one
		if one.code == "" {
			a.ends[c].Reset(time.Until(one.until))
		}
		if len(a.against()) < before {
			a.mended()
		}
	})
}

// says tells whether the last word of a cause is a no with this code, also one of the last controller.
func (a *admission) says(c cause, code string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.said[c] != nil && a.said[c].code == code
}

// Leave closes the pool for good, whatever is said after it. A stop begins with it, and not with
// the pool, which the next yes would open again.
func (a *admission) Leave() { a.change(func() { a.left = true }) }

// change closes the pool when something is against it from now on, and has Run look.
func (a *admission) change(what func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	what()
	if a.open && len(a.against()) > 0 {
		a.open = false
		a.admit(false)
	}
	select {
	case a.news <- struct{}{}:
	default: // Run has not looked yet since the last news.
	}
}

// against gives all that keeps jobs away now, and the first is what the state shows: the noes, a
// stop, and then who has not spoken yet. It is called with the lock held.
func (a *admission) against() (all []word) {
	var silent []word
	for c, one := range a.said {
		switch {
		case one == nil:
			silent = append(silent, word{code: starting, text: everyCause[c].unseen + " since the controller started"})
		case one.code != "":
			all = append(all, *one)
		case !time.Now().Before(one.until): // The timer that is to tell may come later than this.
			all = append(all, word{code: everyCause[c].codes[0], text: everyCause[c].unseen + " for too long"})
		}
	}
	if a.left {
		all = append(all, word{code: stopping, text: "the controller stops"})
	}
	return append(all, silent...)
}

// Run writes down whether the machine takes jobs, and opens the pool, until ctx ends.
func (a *admission) Run(ctx context.Context) {
	for {
		err := a.keep(ctx)
		if ctx.Err() != nil {
			return
		}
		a.refused.tell(a.log, "whether this machine takes jobs", err)
		var next <-chan time.Time
		if err != nil {
			next = time.After(again)
		}
		select {
		case <-ctx.Done():
			return
		case <-a.news:
		case <-next:
		}
	}
}

func (a *admission) keep(ctx context.Context) error {
	if !a.recalled {
		if err := a.recall(ctx); err != nil {
			return err
		}
		a.recalled = true
	}
	a.mu.Lock()
	against := a.against()
	a.mu.Unlock()
	a.tell(ctx, against)
	now := state.Admission{State: state.AdmissionOpen}
	if len(against) > 0 {
		now = state.Admission{State: state.AdmissionClosed, Code: against[0].code, Message: against[0].text}
	}
	judged := judges(now.Code) && (len(against) == 0 || !against[0].former)
	if a.kept != now || judged && !a.judged {
		if err := a.store.Update(ctx, func(tx *state.Tx) error {
			if judged {
				if err := tx.RecordStarted(); err != nil {
					return err
				}
			}
			if len(against) == 0 {
				return tx.OpenAdmission()
			}
			return tx.CloseAdmission(now.Code, now.Message)
		}); err != nil {
			return err
		}
		a.kept, a.judged = now, a.judged || judged
	}
	if len(against) == 0 && a.opens() {
		a.told = nil
		a.log.Info("this machine takes jobs")
	}
	return nil
}

// opens opens the pool, and says whether it was closed. Something may have come against it while
// the store was asked, and then Run has more to look at.
func (a *admission) opens() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.open || len(a.against()) > 0 {
		return false
	}
	a.open = true
	a.admit(true)
	return true
}

// recall takes up why the last controller kept jobs away. That is the word of its cause until it
// speaks again, so its moment stays over a restart. A yes of the last controller holds nothing.
func (a *admission) recall(ctx context.Context) error {
	var host state.Host
	if err := a.store.View(ctx, func(v *state.View) (err error) { host, err = v.Host(); return err }); err != nil {
		return err
	}
	found := false
	a.mu.Lock()
	for c := range everyCause {
		if a.said[c] == nil && slices.Contains(everyCause[c].codes, host.Admission.Code) {
			a.said[c], found = &word{code: host.Admission.Code, text: host.Admission.Message, former: true}, true
		}
	}
	// The disk or the networks may have been shown before it, or why the machine could not be checked.
	if one := a.said[causeIsolation]; len(host.IsolationFailures) > 0 && (one == nil || one.code == isolationUnchecked) {
		text := "the last check of this machine found that these do not hold: " + strings.Join(host.IsolationFailures, ", ")
		a.said[causeIsolation] = &word{code: isolationFailed, text: text, former: true}
	}
	a.mu.Unlock()
	if found { // Whoever speaks meanwhile waits for no log.
		a.log.Info("no job started on this machine as the last controller ended", "code", host.Admission.Code, "reason", host.Admission.Message)
	}
	return nil
}

// tell logs all that is against the machine, also what stands behind another and is not in the
// state. Each code is logged once until the machine takes jobs again: a cause may change its
// reason at each look, and the log may be on the disk that is full. What the last controller
// said does not count, or the reason that this one finds would be the second with that code.
func (a *admission) tell(ctx context.Context, against []word) {
	for _, one := range against {
		if one.former || slices.Contains(a.told, one.code) {
			continue
		}
		a.told = append(a.told, one.code)
		level := slog.LevelWarn
		if one.code == starting || one.code == stopping {
			level = slog.LevelInfo
		}
		a.log.Log(ctx, level, "no job starts on this machine", "code", one.code, "reason", one.text)
	}
}

// trouble is something that fails in a loop. It is logged once until it does not fail any more,
// since the log may be on the disk that is full. Loops that share one need no lock.
type trouble struct{ goesOn atomic.Bool }

func (t *trouble) say(log *slog.Logger, text string, err error) {
	if before := t.goesOn.Swap(err != nil); err != nil && !before {
		log.Warn(text, "error", err)
	}
}

// over has what comes next logged as another trouble.
func (t *trouble) over() { t.goesOn.Store(false) }

// tell is of a store that refuses what a loop writes.
func (t *trouble) tell(log *slog.Logger, what string, err error) {
	t.say(log, "the state does not take "+what, err)
}
