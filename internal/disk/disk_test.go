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
func on(device uint64, free, total int64, paths ...string) Space {
	return Space{device: device, FreeBytes: free, TotalBytes: total, Paths: paths}
}

func (s Space) inodes(free, total int64) Space {
	s.Inodes = &Inodes{Free: free, Total: total}
	return s
}

func same(t *testing.T, got []Space, want ...Space) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the measure is %+v; want %+v", got, want)
	}
}

// TestAPathIsToldWithTheOthersOfItsDisk, with the least that any of them says. One that is not there
// hides no other.
func TestAPathIsToldWithTheOthersOfItsDisk(t *testing.T) {
	m := New("/", "/state", "/none", "/quota", "/cache", "/late")
	m.ask = func(path string) (Space, error) {
		space, there := map[string]Space{
			"/":      on(1, 7, 100),
			"/state": on(1<<32+1, 7, 100),
			"/quota": on(1, 8, 10).inodes(4, 5), // which has more left than its disk
			"/cache": on(1, 5, 100).inodes(3, 20),
			"/late":  on(1, 6, 100),
		}[path]
		if !there {
			return Space{}, fs.ErrNotExist
		}
		return space, nil
	}
	got, err := m.Measure(t.Context())
	same(t, got, on(1, 5, 10, "/", "/quota", "/cache", "/late").inodes(3, 5), on(1<<32+1, 7, 100, "/state"))
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "/none") {
		t.Errorf("the error is %v", err)
	}
}

// TestADiskThatHangsHidesNoOther, and is asked once: nothing ends a question to it, so each one more
// would be a thread that stays. The answer that comes late is as old as its question, so the disk is
// asked again, and what a measure gives is what is free then.
func TestADiskThatHangsHidesNoOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, letGo, asked, free := New("/gone", "/"), make(chan struct{}), 0, int64(50)
		m.ask = func(path string) (Space, error) {
			if path == "/" {
				return on(1, 50, 100), nil
			}
			asked++
			was := free
			<-letGo
			return on(2, was, 100), nil
		}
		measure := func() ([]Space, error) {
			defer synctest.Wait()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			return m.Measure(ctx)
		}
		for range 3 {
			began := time.Now()
			got, err := measure()
			same(t, got, on(1, 50, 100, "/"))
			if took := time.Since(began); took != time.Second || !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "/gone") {
				t.Errorf("it took %s, with the error %v", took, err)
			}
		}
		if asked != 1 {
			t.Errorf("it was asked %d times", asked)
		}
		free = 3
		time.AfterFunc(time.Millisecond, func() { close(letGo) }) // while the next measure waits
		got, err := measure()
		if err != nil {
			t.Error(err)
		}
		same(t, got, on(2, 3, 100, "/gone"), on(1, 50, 100, "/"))
	})
}
