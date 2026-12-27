package githubactions

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/assignment"
	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

func offer(key assignment.SourceWorkloadKey, request int64) assignment.WorkloadAssignment {
	return assignment.WorkloadAssignment{
		SourceWorkloadKey: key, TenantKey: "acme", ProjectKey: "app",
		SourceRequestID: request,
	}
}

// TestOfferableRefusesToGuessBetweenSharedIDs. The request id is the only
// handle AcquireJobs speaks, and the domain type is explicit that it is
// never an identity. So two availables carrying the same id make a grant
// for that id ambiguous, and the wire says nothing more: claiming the
// first would run a job that was not granted while losing the one that
// was. Refusing to offer either leaves both queued upstream, which is
// what a declined offer already looks like.
func TestOfferableRefusesToGuessBetweenSharedIDs(t *testing.T) {
	for name, tc := range map[string]struct {
		available []assignment.WorkloadAssignment
		wantIDs   []int64
		wantKeys  []string
	}{
		"distinct ids are all offered": {
			available: []assignment.WorkloadAssignment{offer("a", 7), offer("b", 9)},
			wantIDs:   []int64{7, 9},
			wantKeys:  []string{"a", "b"},
		},
		"the broker's order is kept": {
			available: []assignment.WorkloadAssignment{offer("a", 9), offer("b", 7)},
			wantIDs:   []int64{9, 7},
			wantKeys:  []string{"a", "b"},
		},
		"a shared id takes both out": {
			available: []assignment.WorkloadAssignment{offer("a", 7), offer("b", 7), offer("c", 9)},
			wantIDs:   []int64{9},
			wantKeys:  []string{"c"},
		},
		"zero is an id like any other": {
			available: []assignment.WorkloadAssignment{offer("a", 0)},
			wantIDs:   []int64{0},
			wantKeys:  []string{"a"},
		},
		"and zero shared is still ambiguous": {
			available: []assignment.WorkloadAssignment{offer("a", 0), offer("b", 0)},
			wantIDs:   []int64{},
			wantKeys:  []string{},
		},
		"nothing offered": {
			available: nil,
			wantIDs:   []int64{},
			wantKeys:  []string{},
		},
	} {
		ids, byID := offerable(tc.available)
		if !slices.Equal(ids, tc.wantIDs) {
			t.Errorf("%s: offered %v; want %v", name, ids, tc.wantIDs)
		}
		var keys []string
		for _, id := range ids {
			keys = append(keys, string(byID[id].SourceWorkloadKey))
		}
		if !slices.Equal(keys, tc.wantKeys) && !(len(keys) == 0 && len(tc.wantKeys) == 0) {
			t.Errorf("%s: paired %v; want %v", name, keys, tc.wantKeys)
		}
		if len(byID) != len(ids) {
			t.Errorf("%s: %d ids offered but %d pairings; every offer must name one workload",
				name, len(ids), len(byID))
		}
	}
}

// TestOfferablePairingIsSpentOnce. A grant is consumed by the workload it
// names, so a broker that answers with the same id twice claims one
// workload and strands the repeat rather than running the job twice.
func TestOfferablePairingIsSpentOnce(t *testing.T) {
	ids, byID := offerable([]assignment.WorkloadAssignment{offer("a", 7)})
	if len(ids) != 1 {
		t.Fatalf("offered %v; want the one available", ids)
	}

	// The broker answers with the same grant twice. The production merge
	// is what spends the pairing -- the previous form of this test
	// deleted from the map itself and asserted the deletion, which is
	// Go's delete builtin under test, not this package: the merge could
	// stop spending pairings and every test here stayed green while one
	// CI job was admitted twice.
	var out Message
	mergeAcquired(&out, []int64{7, 7}, byID)
	if len(out.Acquired) != 1 {
		t.Fatalf("acquired %d workloads from a duplicated grant; want 1 -- the job would be admitted twice", len(out.Acquired))
	}
	if len(out.StrandedGrants) != 1 || out.StrandedGrants[0] != 7 {
		t.Errorf("stranded = %v; want the duplicate named, which is what makes it visible", out.StrandedGrants)
	}
}

// TestARefusedSessionIsAConflictByItsStatus: a restart after a crash waits
// for the dead session only while this refusal can be told from every other
// failure. The status does it, whatever words come with it. That GitHub
// answers with that status is what the live contract holds.
func TestARefusedSessionIsAConflictByItsStatus(t *testing.T) {
	for status, want := range map[int]bool{
		http.StatusConflict:  true,
		http.StatusForbidden: false,
	} {
		server := httptest.NewTestServer(t, authenticating(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			fmt.Fprint(w, `{"message":"words of the day"}`)
		}))
		client, err := NewClient(ClientConfig{
			ConfigURL:  "https://example.com/acme/app",
			Credential: credential.Secret{Token: secret.Hide("t0ken")},
			Transport:  server.Client().Transport,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.OpenSession(t.Context(), 7, "owner")
		if err == nil || !strings.Contains(err.Error(), "words of the day") {
			t.Fatalf("OpenSession = %v; want the refusal of the session", err)
		}
		if got := errors.Is(err, ErrSessionConflict); got != want {
			t.Errorf("an answer of %d is a conflict: %t; want %t (%v)", status, got, want, err)
		}
	}
}

// authenticating answers the requests that authenticate a client, of a token
// or of an App, and gives every other one to next.
func authenticating(next http.HandlerFunc) http.Handler {
	part := base64.RawURLEncoding.EncodeToString
	token := part([]byte(`{"alg":"none"}`)) + "." +
		part(fmt.Appendf(nil, `{"exp":%d}`, time.Now().Add(time.Hour).Unix())) + "."
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/access_tokens"):
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"token":"installation"}`)
		case strings.HasSuffix(r.URL.Path, "/registration-token"):
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"token":"registration"}`)
		case strings.HasSuffix(r.URL.Path, "/runner-registration"):
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			fmt.Fprintf(w, `{"url":"%s://%s/tenant","token":%q}`, scheme, r.Host, token)
		default:
			next(w, r)
		}
	})
}
