// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestASetEntersBeforeItsCredentialIsKnown, and closed: the runners of another controller are led to
// their end, and nobody starts for the job that waits. That GitHub cannot be asked yet is no trouble.
func TestASetEntersBeforeItsCredentialIsKnown(t *testing.T) {
	play(t, 2, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		j := b.queue(of, 10*time.Minute)
		b.pass(time.Minute)
		b.stop()
		hold := of.hold
		of.hold = nil
		b.begin(2)
		s := b.served(of)
		if s.Closed = true; b.Serve(s) != nil || b.Close(1) {
			t.Error("its profile does not fit, or it is over before anybody looked for its runners")
		}
		b.run()
		next := b.queue(of, time.Minute)
		b.pass(time.Hour)
		if all := b.open(); len(all) != 1 || all[0].State != Removed || !all[0].AbsentAtGitHubSince.IsZero() || j.over.Sub(j.began) != 10*time.Minute {
			t.Errorf("the job is %s, and the book has %+v", j, all)
		}
		if b.Close(1) || !next.began.IsZero() || b.book.started() != 1 || b.logged() != "" {
			t.Errorf("the next job is %s, and the log has %q", next, b.logged())
		}
		b.hub.is(func() { of.hold = hold })
		b.pass(time.Minute)
		if !b.Close(1) {
			t.Errorf("GitHub can be asked, and the book has %+v", b.open())
		}
		if err := b.again(of); err != nil {
			t.Error(err)
		}
		b.pass(boot + time.Minute)
		if next.over.IsZero() || b.logged() != "" {
			t.Errorf("once it serves its job is %s, and the log has %q", next, b.logged())
		}
	})
}

// TestASetWithNoCredentialTakesNoJob, though it serves: a runner of it would get no credential.
func TestASetWithNoCredentialTakesNoJob(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		hold := of.hold
		of.hold = nil
		b.run()
		j := b.queue(of, time.Minute)
		b.pass(time.Hour)
		if room, _ := b.Room(1); room != 0 || j.back != nil || b.book.started() != 0 || b.logged() != "" {
			t.Errorf("it has room for %d jobs, its own is %s, and the log has %q", room, j, b.logged())
		}
		b.hub.is(func() { of.hold = hold })
		b.pass(5 * time.Minute)
		if j.over.IsZero() {
			t.Errorf("GitHub can be asked, and the job is %s", j)
		}
	})
}

// TestASetHearsThePauseOfItsCredential, also when it is another one than the set entered with:
// GitHub asked another set that has it to wait.
func TestASetHearsThePauseOfItsCredential(t *testing.T) {
	for name, enters := range map[string]*Hold{"it entered with none": nil, "it entered with another": new(Hold)} {
		t.Run(name, func(t *testing.T) {
			play(t, 4, func(b *bench) {
				first, of := b.set(1, 1), b.set(2, 1)
				first.limit, of.hold = 14*time.Minute, enters
				b.run()
				b.queue(first, time.Minute)
				b.pass(boot + time.Second)
				b.hub.is(func() { of.hold = first.hold })
				if err := b.again(of); err != nil {
					t.Error(err)
				}
				b.pass(time.Second)
				j := b.queue(of, time.Minute)
				b.pass(13 * time.Minute)
				if room, _ := b.Room(2); room != 0 || b.book.started() != 1 {
					t.Errorf("it has room for %d jobs, and %d runners were started", room, b.book.started())
				}
				b.pass(5 * time.Minute)
				if j.over.IsZero() {
					t.Errorf("the pause is over, and the job is %s", j)
				}
			})
		})
	}
}

// TestTheAccessThatIsToldLastCounts, and not only what the first one gives by now.
func TestTheAccessThatIsToldLastCounts(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		of.hold.Heard(&Limited{For: time.Hour, Err: errWorks})
		s := b.served(of)
		s.GitHub = func() (GitHub, *Hold) { return of, new(Hold) }
		if err := b.Serve(s); err != nil {
			t.Fatal(err)
		}
		j := b.queue(of, time.Minute)
		b.pass(5 * time.Minute)
		if j.over.IsZero() {
			t.Errorf("its credential is another one, and its job is %s", j)
		}
	})
}

// TestASetThatIsOverIsAskedForNoCredential: nobody starts in it, and none of its runners is left.
func TestASetThatIsOverIsAskedForNoCredential(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.hub.make(1, 1)
		var asked atomic.Int64
		s := b.served(of)
		s.GitHub = func() (GitHub, *Hold) {
			asked.Add(1)
			return of.access()
		}
		if err := b.Serve(s); err != nil {
			t.Fatal(err)
		}
		b.run()
		b.queue(of, time.Minute)
		b.pass(30 * time.Second)
		b.Close(1)
		b.pass(5 * time.Minute)
		before := asked.Load()
		b.pass(time.Hour)
		if n := asked.Load() - before; n != 0 || before == 0 || !b.Close(1) {
			t.Errorf("it is asked for %d times until its set is over, and %d times in the hour after", before, n)
		}
	})
}

// TestWhoAsksIsThatOfAfterTheBook, whose answer may take long: GitHub asked to wait meanwhile.
func TestWhoAsksIsThatOfAfterTheBook(t *testing.T) {
	play(t, 1, func(b *bench) {
		b.Book = unhurried{Ledger: b.book, provisions: time.Minute}
		of := b.set(1, 1)
		b.run()
		b.queue(of, time.Minute)
		b.pass(boot + time.Second)
		of.hold.Heard(&Limited{For: 30 * time.Minute, Err: errWorks})
		b.pass(2 * time.Minute)
		b.hub.is(func() {
			if of.last != 0 {
				t.Error("GitHub was asked for a runner in the pause of its credential")
			}
		})
	})
}

// changing is a scale set whose credential becomes another one while GitHub is asked for a runner, or
// to let one go.
type changing struct {
	*remote
	to    *Hold
	as    string // the call that finds it so
	limit time.Duration
}

func (c changing) asks(call string) error {
	if call != c.as {
		return nil
	}
	c.is(func() { c.hold = c.to })
	return &Limited{For: c.limit, Err: errWorks}
}

func (c changing) NewRunner(ctx context.Context, name string) (int64, secret.Text, error) {
	if err := c.asks("new"); err != nil {
		return 0, secret.Text{}, err
	}
	return c.remote.NewRunner(ctx, name)
}

func (c changing) RemoveRunner(ctx context.Context, githubID int64) (bool, error) {
	if err := c.asks("remove"); err != nil {
		return false, err
	}
	return c.remote.RemoveRunner(ctx, githubID)
}

// TestAPauseIsOfTheCredentialThatAsked, and the set goes on by the one that it has now.
func TestAPauseIsOfTheCredentialThatAsked(t *testing.T) {
	for name, tc := range map[string]struct {
		as   string
		goes bool // the job, before its runner is there
	}{
		"for a runner":         {"new", false},
		"to let one go":        {"remove", true},
		"to have it no longer": {"remove", false},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, 1, func(b *bench) {
				of := b.hub.make(1, 1)
				former, latter := of.hold, new(Hold)
				s := b.served(of)
				s.GitHub = func() (GitHub, *Hold) {
					if _, hold := of.access(); hold != former {
						return of, hold
					}
					return changing{of, latter, tc.as, 14 * time.Minute}, former
				}
				if err := b.Serve(s); err != nil {
					t.Fatal(err)
				}
				b.run()
				b.pass(3 * time.Minute) // A controller scales down nobody as it begins.
				j := b.queue(of, time.Minute)
				b.pass(boot / 2)
				if tc.goes {
					b.hub.is(func() { // No message says it.
						j.back.Stop()
						of.here = nil
					})
				}
				b.pass(5 * time.Minute)
				b.Close(1)
				b.pass(time.Second)
				if time.Until(former.Until()) <= 0 || !latter.Until().IsZero() || !b.Close(1) || j.over.IsZero() != tc.goes || j.strikes != 0 {
					t.Errorf("GitHub is left alone until %s by the first and until %s by the second, the job is %s, and the book has %+v",
						former.Until(), latter.Until(), j, b.open())
				}
			})
		})
	}
}

// TestAWaitForGitHubIsThatOfTheCredentialOfNow: a runner is over, and is taken out of GitHub by
// another credential than the one that has to wait for an hour.
func TestAWaitForGitHubIsThatOfTheCredentialOfNow(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		b.queue(of, time.Minute)
		b.pass(30 * time.Second)
		of.hold.Heard(&Limited{For: time.Hour, Err: errWorks})
		b.Close(1)
		b.pass(10 * time.Minute)
		if b.Close(1) {
			t.Error("the set is over, and GitHub was not asked for its runner")
		}
		b.hub.is(func() { of.hold = new(Hold) })
		b.pass(time.Minute)
		if !b.Close(1) {
			t.Errorf("the set is not over, and the book has %+v", b.open())
		}
	})
}

// TestTheCredentialIsAskedForWithThePoolFree: whoever knows it may have to wait for whoever tells
// the pool of a set at that moment.
func TestTheCredentialIsAskedForWithThePoolFree(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.hub.make(1, 1)
		s := b.served(of)
		var looks atomic.Bool
		var asked atomic.Int64
		s.GitHub = func() (GitHub, *Hold) {
			for tries := 1; looks.Load(); tries++ { // In a bubble no time goes by while anybody else has the lock.
				if asked.Add(1); b.mu.TryLock() {
					b.mu.Unlock()
					break
				}
				if tries == 100 {
					t.Error("the pool is locked by whoever asks")
					break
				}
				<-time.After(time.Nanosecond)
			}
			return of.access()
		}
		if err := b.Serve(s); err != nil {
			t.Fatal(err)
		}
		b.run()
		b.pass(time.Second)
		looks.Store(true)
		b.Session(1, true)
		b.pass(time.Second)
		if asked.Load() == 0 {
			t.Error("nobody asked")
		}
	})
}

// TestAStartThatFailsAsASetIsAskedAbout is followed by no other before its pause is over: the pass
// does not take the runner for one that is over and its set for one that never failed.
func TestAStartThatFailsAsASetIsAskedAbout(t *testing.T) {
	play(t, 2, func(b *bench) {
		of := b.hub.make(1, 1)
		b.engine.broken, b.engine.clears = 1, time.Minute
		var looks atomic.Bool
		s := b.served(of)
		s.GitHub = func() (GitHub, *Hold) {
			if looks.CompareAndSwap(true, false) {
				<-time.After(boot) // Its runner fails meanwhile.
			}
			return of.access()
		}
		if err := b.Serve(s); err != nil {
			t.Fatal(err)
		}
		b.run()
		b.Heard(1, 1, false)
		b.pass(boot / 2)
		looks.Store(true)
		b.Session(1, true)
		b.pass(boot/2 + Wait(1) - time.Second)
		if n := b.book.started(); n != 1 {
			t.Errorf("%d runners were started before the pause of the first was over", n)
		}
		b.pass(time.Second)
		if n := b.book.started(); n != 2 {
			t.Errorf("%d runners were started once it was over", n)
		}
	})
}
