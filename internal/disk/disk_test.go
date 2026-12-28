// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package disk

import (
	"context"
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// on is what a path of a disk answers.
func on(device uint64, free, total int64) Space {
	return Space{device: device, FreeBytes: free, TotalBytes: total}
}

// holds is what the measure of some paths has to be.
func holds(s Space, paths ...string) Space {
	s.Paths = paths
	return s
}

func (s Space) inodes(free, total int64) Space {
	s.Inodes = &Inodes{Free: free, Total: total}
	return s
}

// over gives a meter of a machine that is not this one. A path that it does not have
// is not there.
func over(machine map[string]Space, path string, others ...string) *Meter {
	m := New(path, others...)
	m.ask = func(path string) (Space, error) {
		if s, there := machine[path]; there {
			return s, nil
		}
		return Space{}, fs.ErrNotExist
	}
	return m
}

func same(t *testing.T, got []Space, want ...Space) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the measure is %+v; want %+v", got, want)
	}
}

func TestAPathIsToldWithTheOthersOfItsDisk(t *testing.T) {
	for name, c := range map[string]struct {
		root, state, cache Space
		want               []Space
	}{
		"one disk": {on(1, 50, 100), on(1, 50, 100), on(1, 50, 100),
			[]Space{holds(on(1, 50, 100), "/", "/state", "/cache")}},
		"another disk between the two": {on(1, 50, 100), on(1<<32+1, 7, 100), on(1, 50, 100),
			[]Space{holds(on(1, 50, 100), "/", "/cache"), holds(on(1<<32+1, 7, 100), "/state")}},
		"a job writes meanwhile": {on(1, 50, 100).inodes(9, 20), on(1, 40, 100).inodes(8, 20), on(1, 45, 100).inodes(10, 20),
			[]Space{holds(on(1, 40, 100).inodes(8, 20), "/", "/state", "/cache")}},
		"the size moves with what is free": {on(1, 50, 100), on(1, 40, 90), on(1, 45, 95),
			[]Space{holds(on(1, 40, 90), "/", "/state", "/cache")}},
		"a quota that is nearly used up": {on(1, 50, 100).inodes(9, 20), on(1, 2, 10).inodes(1, 5), on(1, 50, 100).inodes(9, 20),
			[]Space{holds(on(1, 2, 10).inodes(1, 5), "/", "/state", "/cache")}},
		"a quota with more left than its disk": {on(1, 5, 100).inodes(3, 20), on(1, 8, 10).inodes(4, 5), on(1, 5, 100).inodes(3, 20),
			[]Space{holds(on(1, 5, 10).inodes(3, 5), "/", "/state", "/cache")}},
		"inodes that one answer alone counts": {on(1, 50, 100), on(1, 50, 100).inodes(8, 20), on(1, 50, 100),
			[]Space{holds(on(1, 50, 100).inodes(8, 20), "/", "/state", "/cache")}},
	} {
		t.Run(name, func(t *testing.T) {
			m := over(map[string]Space{"/": c.root, "/state": c.state, "/cache": c.cache}, "/", "/state", "/cache")
			got, err := m.Measure(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			same(t, got, c.want...)
		})
	}
}

// TestAPathThatFailedIsAskedAgain: a disk that comes back has to be found.
func TestAPathThatFailedIsAskedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		machine := map[string]Space{}
		m := over(machine, "/state")
		if _, err := m.Measure(t.Context()); err == nil {
			t.Fatal("a path that is not there was measured")
		}
		machine["/state"] = on(1, 50, 100)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		got, err := m.Measure(ctx)
		if err != nil {
			t.Fatal(err)
		}
		same(t, got, holds(on(1, 50, 100), "/state"))
	})
}

func TestAPathThatIsNotThereHidesNoOther(t *testing.T) {
	m := over(map[string]Space{"/": on(1, 50, 100), "/state": on(2, 7, 100)}, "/first", "/", "/second", "/state")
	got, err := m.Measure(t.Context())
	same(t, got, holds(on(1, 50, 100), "/"), holds(on(2, 7, 100), "/state"))
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "/first") || !strings.Contains(err.Error(), "/second") {
		t.Errorf("the error is %v", err)
	}
}

// hangs is a machine whose first path gives no answer until it is let go.
type hangs struct {
	*Meter
	asked int // how often that path was asked
	free  int64
	letGo chan struct{}
}

func hanging() *hangs {
	h := &hangs{free: 50, letGo: make(chan struct{})}
	h.Meter = New("/gone", "/")
	h.ask = func(path string) (Space, error) {
		if path == "/" {
			return on(1, 50, 100), nil
		}
		h.asked++
		free := h.free
		<-h.letGo
		return on(2, free, 100), nil
	}
	return h
}

// measure waits for a second at most, and leaves the path that hangs at its wait.
func (h *hangs) measure(t *testing.T) ([]Space, error) {
	defer synctest.Wait()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	return h.Measure(ctx)
}

func TestADiskThatHangsHidesNoOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := hanging()
		defer close(h.letGo)
		// Again and again, since which of the two is seen first may be luck.
		for range 10 {
			began := time.Now()
			got, err := h.measure(t)
			if took := time.Since(began); took != time.Second {
				t.Errorf("it took %s", took)
			}
			same(t, got, holds(on(1, 50, 100), "/"))
			if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "/gone") {
				t.Errorf("the error is %v", err)
			}
		}
	})
}

func TestTheCauseOfTheEndIsTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := hanging()
		defer close(h.letGo)
		why := errors.New("the controller stops")
		ctx, cancel := context.WithCancelCause(t.Context())
		cancel(why)
		if _, err := h.Measure(ctx); !errors.Is(err, why) {
			t.Errorf("the error is %v", err)
		}
	})
}

// TestADiskThatHangsIsAskedOnce: nothing ends a question to it, so each one more would
// be a thread that stays.
func TestADiskThatHangsIsAskedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := hanging()
		defer close(h.letGo)
		for range 3 {
			if _, err := h.measure(t); err == nil {
				t.Error("a disk that hangs was measured")
			}
		}
		if h.asked != 1 {
			t.Errorf("it was asked %d times", h.asked)
		}
	})
}

// TestAnAnswerThatCameLateIsNotAMeasure: what is free may be another number by the time
// of the next one, whether the answer comes before that or while it waits.
func TestAnAnswerThatCameLateIsNotAMeasure(t *testing.T) {
	for name, during := range map[string]time.Duration{"before the next one": 0, "during the next one": time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := hanging()
				if _, err := h.measure(t); err == nil {
					t.Error("a disk that hangs was measured")
				}
				h.free = 3
				if during == 0 {
					close(h.letGo)
					synctest.Wait()
				} else {
					time.AfterFunc(during, func() { close(h.letGo) })
				}
				began := time.Now()
				got, err := h.measure(t)
				if took := time.Since(began); err != nil || took != during {
					t.Fatalf("it took %s, and gave %v", took, err)
				}
				same(t, got, holds(on(2, 3, 100), "/gone"), holds(on(1, 50, 100), "/"))
			})
		})
	}
}

// TestADiskThatHangsKeepsNoOtherFromItsAnswer: one that hung before answers while another
// hangs now, and is asked again in the same measure.
func TestADiskThatHangsKeepsNoOtherFromItsAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, let := New("/gone", "/back"), map[string]chan struct{}{"/gone": make(chan struct{}), "/back": make(chan struct{})}
		m.ask = func(path string) (Space, error) { <-let[path]; return on(2, 50, 100), nil }
		defer close(let["/gone"])
		h := hangs{Meter: m}
		if got, err := h.measure(t); len(got) != 0 || err == nil {
			t.Errorf("it gave %+v, %v", got, err)
		}
		time.AfterFunc(time.Millisecond, func() { close(let["/back"]) })
		got, err := h.measure(t)
		same(t, got, holds(on(2, 50, 100), "/back"))
		if err == nil || strings.Contains(err.Error(), "/back") {
			t.Errorf("the error is %v", err)
		}
	})
}
