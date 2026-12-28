// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package again

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestADownloadIsTriedThreeTimes(t *testing.T) {
	lost, stopped := errors.New("the network is down"), errors.New("the call ended")
	for _, test := range []struct {
		name  string
		fails int           // how many tries fail
		ends  time.Duration // when the call ends
		want  error
		tried int
		took  time.Duration
	}{
		{"the third passes", 2, time.Hour, nil, 3, 20 * time.Second},
		{"none passes", 5, time.Hour, lost, 3, 20 * time.Second},
		{"the call ends in a pause", 5, time.Second, stopped, 1, time.Second},
		{"the call ends in a try", 5, 0, lost, 1, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, end := context.WithTimeoutCause(t.Context(), test.ends, stopped)
				defer end()
				start, tried := time.Now(), 0
				err := Do(ctx, func(string) {}, func(context.Context) error {
					if tried++; tried <= test.fails {
						return lost
					}
					return nil
				})
				if took := time.Since(start); !errors.Is(err, test.want) || tried != test.tried || took != test.took {
					t.Errorf("%d tries in %s gave %v; want %d in %s and %v", tried, took, err, test.tried, test.took, test.want)
				}
			})
		})
	}
}
