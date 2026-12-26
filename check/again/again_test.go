// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package again

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestADownloadIsTriedThreeTimes(t *testing.T) {
	lost := errors.New("the network is down")
	stopped := errors.New("the call ended")
	const first = "try 1 of 3: the network is down, and the next comes in 10s"
	const second = "try 2 of 3: the network is down, and the next comes in 10s"
	for _, test := range []struct {
		name  string
		fails int           // how many tries fail
		ends  time.Duration // when the call ends, and 0 when it does not
		takes time.Duration // of each try
		want  string
		tried int
		took  time.Duration
		told  []string
	}{
		{name: "the first passes", tried: 1},
		{name: "the second passes", fails: 1, tried: 2, took: 10 * time.Second, told: []string{first}},
		{name: "the third passes", fails: 2, tried: 3, took: 20 * time.Second, told: []string{first, second}},
		{name: "none passes", fails: 5, want: "after 3 tries: the network is down", tried: 3, took: 20 * time.Second,
			told: []string{first, second}},
		{name: "the call ends in a try", fails: 5, takes: 2 * time.Second, ends: time.Second,
			want: "the network is down", tried: 1, took: 2 * time.Second},
		{name: "the call ends in a pause", fails: 5, ends: time.Second,
			want: "the call ended", tried: 1, took: time.Second, told: []string{first}},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				if test.ends > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeoutCause(ctx, test.ends, stopped)
					defer cancel()
				}
				start, tried, got, told := time.Now(), 0, "", []string(nil)
				err := Do(ctx, func(what string) { told = append(told, what) }, func(context.Context) error {
					time.Sleep(test.takes)
					if tried++; tried <= test.fails {
						return lost
					}
					return nil
				})
				if err != nil {
					got = err.Error()
				}
				if took := time.Since(start); got != test.want || tried != test.tried || took != test.took {
					t.Errorf("%d tries in %s gave %q; want %d in %s and %q", tried, took, got, test.tried, test.took, test.want)
				}
				if !slices.Equal(told, test.told) {
					t.Errorf("it told %q; want %q", told, test.told)
				}
			})
		})
	}
}
