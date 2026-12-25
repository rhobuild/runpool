// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package witness

import (
	"context"
	"net/netip"
	"slices"
	"testing"
	"time"
)

// arrived waits until the witness heard some tries: who sends is not told
// when his number is read.
func arrived(t *testing.T, w *Witness, tries []Try) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	look := time.NewTicker(time.Millisecond)
	defer look.Stop()
	for len(w.Heard(tries)) < len(tries) {
		select {
		case <-look.C:
		case <-ctx.Done():
			t.Fatalf("%d of %d numbers arrived", len(w.Heard(tries)), len(tries))
		}
	}
}

func TestOnlyWhatArrivesIsHeard(t *testing.T) {
	w, err := Listen(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }() // Nobody calls it any more.
	here := []netip.Addr{netip.MustParseAddr("127.0.0.1")}
	sent, unsent, stranger := Plan(here, w.Port()), Plan(here, w.Port()), Plan(here, w.Port())
	w.Expect(sent)
	w.Expect(unsent)

	// The same number by the other form is not the one that is waited for.
	crossed := slices.Clone(unsent)
	crossed[0].Protocol, crossed[1].Protocol = crossed[1].Protocol, crossed[0].Protocol
	if total := Call(t.Context(), slices.Concat(stranger, crossed, sent)); total != 6 {
		t.Fatalf("%d of 6 numbers were sent", total)
	}
	arrived(t, w, sent)
	if heard := w.Heard(unsent); len(heard) > 0 {
		t.Errorf("%v was heard, and nobody sent it", heard)
	}
	if heard := w.Heard(stranger); len(heard) > 0 {
		t.Errorf("%v was heard, and nobody waited for it", heard)
	}
}

func TestEachAddressIsTriedByBothFormsWithItsOwnNumber(t *testing.T) {
	tries := Plan([]netip.Addr{netip.MustParseAddr("10.1.0.1"), netip.MustParseAddr("10.2.0.1")}, 7)
	numbers, forms := make(map[string]bool), make(map[string]bool)
	for _, try := range tries {
		numbers[try.Number] = true
		forms[try.Protocol+" "+try.To.String()] = true
	}
	if len(tries) != 4 || len(numbers) != 4 || len(forms) != 4 {
		t.Errorf("%+v", tries)
	}
}
