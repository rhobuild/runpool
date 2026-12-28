package assignment

import (
	"encoding/hex"
	"strings"
	"testing"
)

// TestFingerprintEncodingsAreNamedContracts: a store has them, and one that
// changed would read each delivery that it knows as another.
func TestFingerprintEncodingsAreNamedContracts(t *testing.T) {
	payload := []WorkloadAssignment{
		{SourceWorkloadKey: "job-old", TenantKey: "acme", ProjectKey: "app",
			SourceRequestID: 7, SourceRunID: 41, Labels: []string{"self-hosted", "linux"}},
	}
	for format, want := range map[DeliveryFingerprintFormat]string{
		FingerprintFormatDelimiterSeparatedSHA256: "afa259201b084fbd9ae269769c205995d2a480c0616aa17a1aceb514dec8211e",
		FingerprintFormatLengthPrefixedSHA256:     "122fb51719df68053f6e058ead239c213b790d5699fdbca288a9008d7d40d55f",
	} {
		digest, known := DeliveryFingerprintForFormat(payload, format)
		if got := hex.EncodeToString(digest[:]); !known || got != want {
			t.Errorf("fingerprint %q = %s; want immutable encoding %s", format, got, want)
		}
	}
	if _, known := DeliveryFingerprintForFormat(payload, "future-encoding-sha256"); known {
		t.Error("an unknown format was accepted")
	}
}

// The fingerprint must be insensitive to arrival order — the provider
// owes no ordering guarantee — and sensitive to every field the domain
// processes, because drift in an uncovered field would slip past the
// fail-closed comparison as if the redelivery were exact.
func TestFingerprintIsCanonical(t *testing.T) {
	a := WorkloadAssignment{SourceWorkloadKey: "job-a", TenantKey: "acme",
		ProjectKey: "app", SourceRequestID: 1, SourceRunID: 10, Labels: []string{"x", "y"}}
	b := WorkloadAssignment{SourceWorkloadKey: "job-b"}
	turned := a
	turned.Labels = []string{"y", "x"}
	for format := range deliveryFingerprintEncoders {
		of := func(payload ...WorkloadAssignment) PayloadFingerprint {
			digest, _ := DeliveryFingerprintForFormat(payload, format)
			return digest
		}
		if of(a, b) != of(b, turned) {
			t.Errorf("fingerprint %q depends on the order of the assignments or of their labels", format)
		}
		for i, mutate := range []func(*WorkloadAssignment){
			func(w *WorkloadAssignment) { w.SourceWorkloadKey = "job-mut" },
			func(w *WorkloadAssignment) { w.TenantKey = "other" },
			func(w *WorkloadAssignment) { w.ProjectKey = "other" },
			func(w *WorkloadAssignment) { w.SourceRequestID = 99 },
			func(w *WorkloadAssignment) { w.SourceRunID = 99 },
			func(w *WorkloadAssignment) { w.Labels = []string{"x,y"} },
		} {
			mutated := a
			mutate(&mutated)
			delimited := format == FingerprintFormatDelimiterSeparatedSHA256 && i == 5 // which joins the labels
			if of(a, b) == of(mutated, b) && !delimited {
				t.Errorf("mutation %d did not change fingerprint %q; that field is uncovered", i, format)
			}
		}
	}
}

// A delivery id is unique within the queue that issued it, and a binding
// outlives its queue: a replacement scale set numbers from the start
// again. The key is stored, so its form is as it was.
func TestDeliveryKeySeparatesQueues(t *testing.T) {
	if got := NewDeliveryKey(7, 41); got != "queue-delivery|7|41" {
		t.Errorf("the key is %q", got)
	}
}

// TestAnAssignmentWithoutAWorkloadKeyIsRefused: it could not be recognised
// again, and would wedge the queue of its binding. The refusal has what an
// operator needs to find the run.
func TestAnAssignmentWithoutAWorkloadKeyIsRefused(t *testing.T) {
	one := WorkloadAssignment{TenantKey: "acme", ProjectKey: "app", SourceRunID: 7}
	if err := one.Validate(); err == nil || !strings.Contains(err.Error(), "acme/app (run 7)") {
		t.Errorf("it is refused with %v", err)
	}
	one.SourceWorkloadKey = "job-1"
	if err := one.Validate(); err != nil {
		t.Errorf("a complete assignment was refused: %v", err)
	}
}
