// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

func TestCallsKeepTheirOrder(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		begin := time.Now()
		l := w.listen(repository, "linux")
		w.Queue(job("linux"))
		l.poll(1)
		if err := l.client.RemoveRunner(w.Context(), 7); err == nil {
			t.Error("a runner that never was could be removed")
		}
		w.Break(simulator.Close, simulator.Times(1, http.StatusNotImplemented))
		if err := l.Close(w.Context()); err == nil {
			t.Error("a session was closed by a call that was refused")
		}
		w.pass(time.Minute)
		l.close()

		var got []string
		all := w.Calls()
		for _, c := range all {
			got = append(got, strings.TrimSpace(string(c.Route)+" "+c.Address+" "+c.Set))
		}
		want := []string{"exchange", "exchange acme/app", "group acme/app", "find acme/app", "create acme/app",
			"open acme/app linux", "poll acme/app linux", "acknowledge acme/app linux", "remove-runner acme/app",
			"close acme/app linux", "close acme/app linux"}
		if !slices.Equal(got, want) {
			t.Errorf("calls = %q\nwant    %q", got, want)
		}
		if last := all[len(all)-1].At.Sub(begin); last != time.Minute {
			t.Errorf("the last call came after %s; want 1m0s", last)
		}
	})
}

// A call that the simulator does not know is one too, or a test that asks for
// silence would not see it.
func TestAnUnknownCallIsKept(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		if status, _ := w.ask("", http.MethodGet, "https://github.com/acme", nil); status != http.StatusNotImplemented {
			t.Errorf("status = %d; want 501", status)
		}
		if got := w.Calls(); len(got) != 1 || got[0].Route != simulator.Unknown {
			t.Errorf("calls = %v; want one that is unknown", got)
		}
	})
}
