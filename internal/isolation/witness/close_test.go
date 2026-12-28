// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package witness

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// TestANumberInFlightAtTheEndIsHeard: who sent it has ended, and it reaches the sockets right
// before the last number does. By TCP he is still being read then.
func TestANumberInFlightAtTheEndIsHeard(t *testing.T) {
	for _, at := range []netip.Addr{four, six} {
		inTown(t, func(t *testing.T, here *town, w *Witness) {
			tries := w.Expect([]netip.Addr{at})
			byTCP, errTCP := tries[0].bytes()
			byUDP, errUDP := tries[1].bytes()
			if err := errors.Join(errTCP, errUDP); err != nil {
				t.Fatal(err)
			}
			arrive := sync.OnceFunc(func() {
				here.udp[family(at)].come <- byUDP
				caller := here.comes(at)
				time.AfterFunc(time.Second, func() {
					if _, err := caller.Write(byTCP); err != nil {
						t.Error(err)
					}
				})
			})
			here.lost = func(Try) bool { arrive(); return false } // Whoever sends a last number comes by here.
			heard, err := w.Close(t.Context())
			if err != nil || !heard[tries[0].Number] || !heard[tries[1].Number] {
				t.Errorf("of %v it hears %v, %v", tries, heard, err)
			}
		})
	}
}

// TestALastNumberThatDoesNotArriveIsAnError, by each socket: what was sent to it before may not have
// arrived either. What did arrive is told all the same.
func TestALastNumberThatDoesNotArriveIsAnError(t *testing.T) {
	for _, lost := range newTries([]netip.Addr{four, six}, 7, TCP, UDP) {
		inTown(t, func(t *testing.T, here *town, w *Witness) {
			began := time.Now()
			tries := w.Expect([]netip.Addr{lost.To.Addr()})
			if _, err := here.call(t.Context(), tries, ""); err != nil {
				t.Fatal(err)
			}
			here.lost = func(try Try) bool {
				return try.Form == lost.Form && family(try.To.Addr()) == family(lost.To.Addr())
			}
			heard, err := w.Close(t.Context())
			if err == nil || !heard[tries[0].Number] || !heard[tries[1].Number] || time.Since(began) != callTime {
				t.Errorf("with no last number to %s by %s it hears %v, %v, after %s", lost.To, lost.Form, heard, err, time.Since(began))
			}
			if _, again := w.Close(t.Context()); !errors.Is(again, err) {
				t.Errorf("a second end gives %v", again)
			}
		})
	}
}

// TestALastNumberGoesToEachAddress: those at which the witness heard itself may have left, however
// many they are, and loopback may not hear, as where it has no IPv6. None that is silent holds up the
// end, and with it a job.
func TestALastNumberGoesToEachAddress(t *testing.T) {
	for name, silent := range map[string]func(netip.Addr) bool{
		"loopback":     netip.Addr.IsLoopback,
		"all the rest": func(one netip.Addr) bool { return !one.IsLoopback() },
	} {
		synctest.Test(t, func(t *testing.T) {
			here := &town{own: many()}
			w, err := here.listen(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			w.Expect([]netip.Addr{four, six})
			here.lost = func(try Try) bool { return silent(try.To.Addr()) }
			began := time.Now()
			if _, err := w.Close(t.Context()); err != nil || time.Since(began) != 0 {
				t.Errorf("where %s is silent it ends after %s with %v", name, time.Since(began), err)
			}
		})
	}
}

// TestAFamilyThatNobodyAwaitsHoldsNothingUp: a machine may have sockets of IPv6 and no address.
func TestAFamilyThatNobodyAwaitsHoldsNothingUp(t *testing.T) {
	inTown(t, func(t *testing.T, here *town, w *Witness) {
		here.lost = func(try Try) bool { return try.To.Addr().Is6() }
		w.Expect([]netip.Addr{four})
		if _, err := w.Close(t.Context()); err != nil {
			t.Errorf("it ends with %v", err)
		}
	})
}

// TestACallerTurnedAwayIsNoSilence: the one whom a crowd kept out may have had the number of a
// job, which then would not be told.
func TestACallerTurnedAwayIsNoSilence(t *testing.T) {
	inTown(t, func(t *testing.T, here *town, w *Witness) {
		w.Expect([]netip.Addr{four})
		for range callersAtOnce + 1 {
			here.comes(four)
		}
		<-time.After(callTime)
		synctest.Wait() // They are gone, and the last number finds room.
		if _, err := w.Close(t.Context()); !errors.Is(err, errCrowd) {
			t.Errorf("it ends with %v", err)
		}
	})
}

// TestASocketThatFailsIsNoSilence, and why it failed is told.
func TestASocketThatFailsIsNoSilence(t *testing.T) {
	fails := errors.New("too many open files")
	inTown(t, func(t *testing.T, here *town, w *Witness) {
		w.Expect([]netip.Addr{four})
		here.tcp["IPv4"].fails <- fails
		synctest.Wait()
		if _, err := w.Close(t.Context()); !errors.Is(err, fails) {
			t.Errorf("it ends with %v", err)
		}
	})
}

// TestACallerWhoSaysNothingEnds: strangers may call too, and none keeps a witness from its end, nor
// from hearing what comes after him.
func TestACallerWhoSaysNothingEnds(t *testing.T) {
	inTown(t, func(t *testing.T, here *town, w *Witness) {
		w.Expect([]netip.Addr{four})
		here.udp["IPv4"].come <- []byte("no number")
		here.comes(four)
		synctest.Wait()
		began := time.Now()
		if _, err := w.Close(t.Context()); err != nil || time.Since(began) != callTime {
			t.Errorf("after %s it ends with %v", time.Since(began), err)
		}
	})
}

// TestAStopEndsAWitnessAtOnce, with an error: who was being read may have had a number.
func TestAStopEndsAWitnessAtOnce(t *testing.T) {
	inTown(t, func(t *testing.T, here *town, w *Witness) {
		w.Expect([]netip.Addr{four})
		here.comes(four)
		synctest.Wait()
		ctx, stop := context.WithTimeout(t.Context(), time.Second)
		defer stop()
		began := time.Now()
		if _, err := w.Close(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(began) != time.Second {
			t.Errorf("after %s it ends with %v", time.Since(began), err)
		}
	})
}
