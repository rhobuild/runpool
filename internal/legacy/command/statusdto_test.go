package command

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/assignment"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/legacy/config"
	"github.com/rhobuild/runpool/v2/internal/legacy/store"
)

func TestStatusReferenceNamesTheImplementedContract(t *testing.T) {
	body, err := os.ReadFile("../../../docs/reference/status-api.md")
	if err != nil {
		t.Fatal(err)
	}
	reference := string(body)
	if !strings.Contains(reference, "**Current version: `"+statusAPIVersion+"`.**") {
		t.Errorf("status reference does not name implemented API %s", statusAPIVersion)
	}
	if !strings.Contains(reference, "`configured_binding_key`") {
		t.Error("status reference omits the configured binding identity field")
	}
	if strings.Contains(reference, "`source_binding_key`") {
		t.Error("status reference exposes the persistence column replaced by configured_binding_key")
	}
}

// TestStatusDocumentShape pins the reporting contract: versioned,
// snake_case, and every collection an array even when empty — a
// consumer branches on length, and a null would make it branch on
// presence instead.
func TestStatusDocumentShape(t *testing.T) {
	doc := statusDocument(store.Snapshot{InstanceID: "i-1", SchemaVersion: 1}, &config.Config{
		Host:  config.Host{Topology: config.HostTopologySharedDaemon},
		Tiers: []config.Tier{{ID: "standard", Parallelism: 1}},
	}, manualReviewSummary{}, daemonObservation{}, "runpool-capsule:dev")
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)

	if !strings.Contains(body, `"api_version":"v2"`) {
		t.Errorf("document is not versioned: %s", body)
	}
	if !strings.Contains(body, `"manual_review_total":0`) {
		t.Errorf("bounded manual-review summary omitted its total: %s", body)
	}
	for _, field := range []string{
		`"bindings":[]`, `"leases":[]`, `"cache_lanes":[]`,
		`"manual_review":[]`, `"containers":[]`, `"networks":[]`,
		`"volumes":[]`, `"discrepancies":[]`,
	} {
		if !strings.Contains(body, field) {
			t.Errorf("empty collection did not serialize as []: want %s in %s", field, body)
		}
	}
	// Every null the document is allowed to carry, named. A field that
	// serializes as null and is not on this list is either a collection
	// that lost its empty slice or a new absence nobody decided was one,
	// and both read to a consumer as "the daemon could not be asked".
	// instance_parallelism was on this list before anything asked for
	// one: it is null whenever no instance-wide ceiling is configured,
	// which is the default. The comment this replaces called
	// disk_pressure "the one legitimate null" and was wrong when it was
	// written -- which is what a spot-check for one field buys, and why
	// this counts them.
	nullable := []string{"disk_pressure", "egress_sandbox", "instance_parallelism"}
	for _, field := range nullable {
		// Named individually rather than counted: a field that quietly
		// grew an omitempty would leave the count right and the key
		// gone, and a consumer told to branch on `served` rather than on
		// which keys exist would never see the difference.
		if !strings.Contains(body, `"`+field+`":null`) {
			t.Errorf("%q is absent from the document rather than null; an absence this "+
				"document reports has to be a key with null in it, or a consumer "+
				"cannot tell it from a field that was never specified: %s", field, body)
		}
	}
	if strings.Contains(body, "null,") || strings.HasSuffix(body, "null}") {
		nulls := strings.Count(body, ":null")
		if nulls != len(nullable) {
			t.Errorf("the document carries %d nulls and %d are accounted for; an "+
				"unlisted null is an absence nobody decided was one: %s",
				nulls, len(nullable), body)
		}
	}
	for _, upper := range []string{"InstanceID", "ConfiguredBindingKey", "LeaseID", "AttemptID"} {
		if strings.Contains(body, upper) {
			t.Errorf("persistence field name %q leaked into the reporting document", upper)
		}
	}
}

func TestConfiguredStatusConfigFromEnvironment(t *testing.T) {
	environ := func(name string) string {
		if name == "RUNPOOL_HOST_TOPOLOGY" {
			return "shared-daemon"
		}
		return ""
	}
	got := configuredStatusConfig(environ)
	if got == nil || got.Host.Topology != "shared-daemon" || got.Tiers[0].Parallelism != 1 {
		t.Fatalf("status config = %+v; want shared-daemon with parallelism one", got)
	}
}

// TestStatusDiscrepanciesCoverEveryKind: agreement judged from
// containers alone once hid every leaked network and volume; the
// comparison must name all three, and must not run at all when the
// daemon could not be asked.
func TestStatusDiscrepanciesCoverEveryKind(t *testing.T) {
	leases := []store.Lease{
		{ID: "lease-live", State: store.LeaseWorkloadRunning},
		{ID: "lease-done", State: store.LeaseReleased},
	}
	obs := daemonObservation{
		containers: []engine.OwnedContainer{
			{Name: "c-orphan", LeaseID: "lease-done"},
			// The instance's own helpers carry no lease. One in flight is
			// the daemon and the books agreeing; one left stopped is a
			// leak, and telling them apart is the whole report.
			{Name: "probe-running", Role: "probe", Running: true},
			{Name: "probe-leaked", Role: "probe"},
		},
		networks: []engine.OwnedResource{
			{ID: "net-orphan", LeaseID: "lease-done"},
			{ID: "uplink", Role: engine.RoleUplink},
		},
		volumes: []engine.OwnedResource{
			{ID: "vol-unclassified"},
			{ID: "lane", Role: engine.RoleCacheLane},
		},
	}
	got := discrepancies(leases, obs)

	for _, want := range []string{
		"container c-orphan belongs to no live lease",
		"container probe-leaked belongs to no live lease",
		"lease lease-live claims to be running with no container",
		"network net-orphan belongs to no live lease",
		"volume vol-unclassified carries no lease and no persistent role",
	} {
		found := false
		for _, d := range got {
			if d == want {
				found = true
			}
		}
		if !found {
			t.Errorf("missing discrepancy %q in %v", want, got)
		}
	}
	for _, d := range got {
		if strings.Contains(d, "uplink") || strings.Contains(d, "lane") {
			t.Errorf("instance infrastructure reported as a discrepancy: %s", d)
		}
		if strings.Contains(d, "probe-running") {
			t.Errorf("a helper still measuring reported as a discrepancy: %s", d)
		}
	}

	// An unreachable daemon yields no comparison, and the document says
	// why instead of claiming agreement.
	doc := statusDocument(store.Snapshot{InstanceID: "i"}, nil, manualReviewSummary{}, daemonObservation{err: errors.New("daemon down")}, "")
	if doc.Discrepancies != nil {
		t.Errorf("discrepancies = %v with an unreachable daemon; want null (not compared)", doc.Discrepancies)
	}
	if doc.EngineError == "" {
		t.Error("an unreachable daemon must be reported in engine_error")
	}
}

func TestSchedulingStatusCountsEveryUnreleasedLease(t *testing.T) {
	one := 1
	cfg := &config.Config{
		Scheduling: config.Scheduling{Parallelism: &one},
		Tiers: []config.Tier{
			{ID: "small", Parallelism: 1},
			{ID: "large", Parallelism: 1},
		},
	}
	leases := []store.Lease{
		{ID: "active", TierID: "large", State: store.LeaseCleaning},
		{ID: "released", TierID: "small", State: store.LeaseReleased},
	}
	got := schedulingStatus(cfg, leases, map[assignment.BindingID]int{7: 3}, "")
	if got.Mode != "global" || got.Active != 1 || got.Available != 0 || got.EffectiveParallelism != 1 {
		t.Fatalf("scheduling = %+v", got)
	}
	if got.Tiers[1].Active != 1 || got.Tiers[1].Available != 0 {
		t.Fatalf("large tier accounting = %+v", got.Tiers[1])
	}
}

// TestReleasedTotalIsTheStoresCountNotTheArrayLength. The leases array
// carries only the most recently finished, so a consumer measuring it
// understates the history by every job past the bound. The figure has to
// come from the store, which is the reason it is published at all.
func TestReleasedTotalIsTheStoresCountNotTheArrayLength(t *testing.T) {
	doc := statusDocument(store.Snapshot{
		InstanceID: "i-1",
		Leases: []store.Lease{
			{ID: "a", State: store.LeaseReleased},
			{ID: "b", State: store.LeaseReleased},
		},
		ReleasedTotal: 4321,
	}, nil, manualReviewSummary{}, daemonObservation{}, "")

	if doc.ReleasedTotal != 4321 {
		t.Errorf("released_total = %d; want the store's count, 4321", doc.ReleasedTotal)
	}
	if doc.ReleasedTotal == len(doc.Leases) {
		t.Errorf("released_total was taken from the array, which is bounded by design")
	}
}

// TestQueuedWorkIsReported. Active counts leases, and an attempt waiting
// for admission has none — so an instance holding a backlog and running
// one job reported exactly like an idle one. A queue that stops draining
// is the shape a stuck binding takes, and it was invisible.
func TestQueuedWorkIsReported(t *testing.T) {
	cfg := &config.Config{Tiers: []config.Tier{{ID: "standard", Parallelism: 2}}}
	got := schedulingStatus(cfg, nil, map[assignment.BindingID]int{1: 4, 2: 2}, "")
	if got.Queued != 6 {
		t.Errorf("queued = %d; want the sum across bindings, 6", got.Queued)
	}
	if idle := schedulingStatus(cfg, nil, nil, ""); idle.Queued != 0 {
		t.Errorf("an instance with nothing waiting reports queued = %d", idle.Queued)
	}
}

// TestTierReportsTheImageItRuns: a deployment that replaced the capsule
// for a tier is outside the configuration the release gates observed, and
// the report says so rather than leaving it to be inferred from a
// configuration file the reader may not have.
func TestTierReportsTheImageItRuns(t *testing.T) {
	const shipped = "ghcr.io/rhobuild/runpool/capsule@sha256:" +
		"4444444444444444444444444444444444444444444444444444444444444444"
	const operators = "ghcr.io/acme/capsule@sha256:" +
		"5555555555555555555555555555555555555555555555555555555555555555"
	cfg := &config.Config{Tiers: []config.Tier{
		{ID: "standard", Parallelism: 1},
		{ID: "heavy", Parallelism: 1, CapsuleImage: operators},
	}}

	got := schedulingStatus(cfg, nil, nil, shipped)
	if len(got.Tiers) != 2 {
		t.Fatalf("tiers = %+v", got.Tiers)
	}
	if got.Tiers[0].CapsuleImage != shipped {
		t.Errorf("a tier naming no image reports %q, want the shipped capsule", got.Tiers[0].CapsuleImage)
	}
	if got.Tiers[1].CapsuleImage != operators {
		t.Errorf("a tier naming an image reports %q, want its own", got.Tiers[1].CapsuleImage)
	}
}

// TestStatusReportsWithoutAResolvableCapsuleImage: a capsule image this
// command cannot resolve is a finding to report, not a reason to answer
// nothing.
//
// Resolving it in the command wiring meant one unset or conflicting
// environment variable returned an error and printed no document at all
// — taking the daemon comparison, the lease list and every other fact
// down with it, and answering a --json caller with prose on stderr and a
// non-zero exit. That is the same parse failure the pre-serve form is
// careful to avoid.
func TestStatusReportsWithoutAResolvableCapsuleImage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RUNPOOL_STATE_DIR", dir)
	st, err := store.Open(dir, store.DefaultRetryBudget)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()

	// A release build refuses an override that disagrees with it, which
	// is the shape an operator meets after setting the variable by hand.
	const release = "ghcr.io/rhobuild/runpool/capsule@sha256:" +
		"1111111111111111111111111111111111111111111111111111111111111111"
	t.Setenv("RUNPOOL_CAPSULE_IMAGE", "ghcr.io/example/other:latest")

	var out, errOut bytes.Buffer
	if err := runStatus(IO{Out: &out, Err: &errOut}, true, release); err != nil {
		t.Fatalf("status refused to answer: %v", err)
	}

	var doc statusDoc
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("the document does not decode: %v\n%s", err, out.String())
	}
	if !doc.Served {
		t.Fatal("the served document was not produced")
	}
	if doc.CapsuleImageError == "" {
		t.Error("the document reports no capsule image error; a reader takes the tier images " +
			"for what a launch would run")
	}
}

// TestBothStatusAnswersShareOneEnvelope: the two forms of the status
// document are the same document.
//
// The pre-serve form used to be a hand-built map that re-spelled every
// tag, so a rename on the struct could leave the two disagreeing with
// nothing to notice — and a consumer branching on `served`, which the
// document tells it to do, would then meet fields it had no name for.
func TestBothStatusAnswersShareOneEnvelope(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RUNPOOL_STATE_DIR", dir)

	decode := func(t *testing.T, raw []byte) statusDoc {
		t.Helper()
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		var doc statusDoc
		if err := dec.Decode(&doc); err != nil {
			t.Fatalf("the document carries a field statusDoc does not name: %v\n%s", err, raw)
		}
		return doc
	}

	// Pre-serve: no state directory has been written yet.
	var out bytes.Buffer
	if err := runStatus(IO{Out: &out, Err: &bytes.Buffer{}}, true, ""); err != nil {
		t.Fatal(err)
	}
	pre := decode(t, out.Bytes())
	if pre.Served {
		t.Error("the pre-serve form claims to be served")
	}
	if pre.StateDir != dir || pre.Detail == "" {
		t.Errorf("the pre-serve form lost its payload: state_dir %q, detail %q", pre.StateDir, pre.Detail)
	}

	// Served: the same envelope, the other branch.
	st, err := store.Open(dir, store.DefaultRetryBudget)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	out.Reset()
	if err := runStatus(IO{Out: &out, Err: &bytes.Buffer{}}, true, ""); err != nil {
		t.Fatal(err)
	}
	if served := decode(t, out.Bytes()); !served.Served {
		t.Error("the served form does not say so")
	}
}

func TestStatusBoundsManualReviewAndPointsToTheNextPage(t *testing.T) {
	const heldAttempts = statusManualReviewPageSize + 1
	dir := t.TempDir()
	t.Setenv("RUNPOOL_STATE_DIR", dir)
	st, err := store.Open(dir, store.DefaultRetryBudget)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Tx(t.Context(), func(tx *store.Tx) error {
		bindingID, err := tx.EnsureBinding("app", "github_actions",
			"v1|repository|https://github.com/acme/app||runpool-standard")
		if err != nil {
			return err
		}
		workloads := make([]assignment.WorkloadAssignment, heldAttempts)
		rows := make([]store.WorkloadRow, heldAttempts)
		for index := range heldAttempts {
			key := fmt.Sprintf("job-%03d", index)
			workloads[index] = assignment.WorkloadAssignment{
				SourceWorkloadKey: assignment.SourceWorkloadKey(key),
			}
			rows[index] = store.WorkloadRow{
				SourceWorkloadKey: assignment.SourceWorkloadKey(key), TenantKey: "acme", ProjectKey: "app",
			}
		}
		if _, err := tx.RecordDelivery(bindingID, "status-pagination", workloads, rows); err != nil {
			return err
		}
		page, err := tx.ReadyAttemptPage(nil, heldAttempts)
		if err != nil {
			return err
		}
		for _, attempt := range page.Attempts {
			if err := tx.HoldForReview(attempt.ID, store.ReviewReasonStartOutcomeUnknown); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runStatus(IO{Out: &out, Err: &bytes.Buffer{}}, true, ""); err != nil {
		t.Fatal(err)
	}
	var doc statusDoc
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.ManualReview) != statusManualReviewPageSize || doc.ManualReviewTotal != heldAttempts {
		t.Fatalf("status review summary = %d of %d; want %d of %d",
			len(doc.ManualReview), doc.ManualReviewTotal, statusManualReviewPageSize, heldAttempts)
	}
	if doc.ManualReviewNextCursor == "" {
		t.Fatal("bounded status summary omitted its continuation cursor")
	}

	code, body, stderr := run(t, "attempts", "list", "--json", "--cursor", doc.ManualReviewNextCursor)
	if code != exitOK {
		t.Fatalf("status continuation = %d; want 0 (%q)", code, stderr)
	}
	var continuation attemptListDocument
	if err := json.Unmarshal([]byte(body), &continuation); err != nil {
		t.Fatal(err)
	}
	if len(continuation.Attempts) != 1 || continuation.Total != heldAttempts {
		t.Fatalf("status continuation = %+v; want the final held attempt", continuation)
	}
}

// TestThePreServeAnswerCarriesOnlyItsOwnFields: before the controller
// has ever run, the document is four keys.
//
// The published shape says so — "it carries exactly api_version, served,
// state_dir and detail" — and encoding the served form's struct there
// emitted every one of its other fields as a zero value. Two of those
// are actively misleading rather than merely noisy: `discrepancies:
// null` is defined by this API as "the daemon could not be asked", and
// `engine_error` being absent then says it could. A reader diagnosing a
// fresh install would be told the daemon is unreachable and given no
// reason why.
func TestThePreServeAnswerCarriesOnlyItsOwnFields(t *testing.T) {
	var out bytes.Buffer
	if err := reportNoState(IO{Out: &out}, true); err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("--json produced %q, which is not a document: %v", out.String(), err)
	}
	want := map[string]bool{"api_version": true, "served": true, "state_dir": true, "detail": true}
	for key := range doc {
		if !want[key] {
			t.Errorf("the pre-serve document carries %q, which belongs to the served form", key)
		}
	}
	for key := range want {
		if _, ok := doc[key]; !ok {
			t.Errorf("the pre-serve document is missing %q", key)
		}
	}
}

// TestAnUnresolvableImageStillReportsWhatTheBuildShips: a capsule image
// this command cannot resolve is labelled, not blanked.
//
// CapsuleImage returns the empty string beside its error, and
// capsule_image_error's own documentation promises the tier entries
// carry what the build ships. Reporting an empty image instead says "no
// image is configured", which is a different finding with a different
// fix, and it is the one a reader would act on because the tier entry is
// where they look.
func TestAnUnresolvableImageStillReportsWhatTheBuildShips(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RUNPOOL_STATE_DIR", dir)
	st, err := store.Open(dir, store.DefaultRetryBudget)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()

	// A quick-start configuration, so the document carries a tier to
	// report an image for.
	t.Setenv(config.EnvHostTopology, string(config.HostTopologySharedDaemon))

	const release = "ghcr.io/rhobuild/runpool/capsule@sha256:" +
		"2222222222222222222222222222222222222222222222222222222222222222"
	t.Setenv("RUNPOOL_CAPSULE_IMAGE", "ghcr.io/example/other:latest")

	var out bytes.Buffer
	if err := runStatus(IO{Out: &out, Err: &bytes.Buffer{}}, true, release); err != nil {
		t.Fatalf("status refused to answer: %v", err)
	}
	var doc statusDoc
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("the document does not decode: %v\n%s", err, out.String())
	}
	if doc.CapsuleImageError == "" {
		t.Fatal("the image resolved; this test asserted nothing")
	}
	if doc.Scheduling == nil || len(doc.Scheduling.Tiers) == 0 {
		t.Fatal("no tier entries to check")
	}
	for _, tier := range doc.Scheduling.Tiers {
		if tier.CapsuleImage == "" {
			t.Errorf("tier %s reports an empty capsule image; want what the build ships, "+
				"which is what capsule_image_error says the entries carry", tier.ID)
		}
	}
}

// TestTheTextFormSaysTheGatewaysAreClosed.
//
// A rediscovery that failed closed every gateway on this host to all
// egress, which is every running job losing its network at once. The
// decision record that made this reportable names it as the case the
// whole change exists for -- and it was reportable in `--json` only.
//
// `runpool status` with no flag is what the runbook calls the first
// command, and what an operator types. Being told nothing by it is being
// told the wrong thing.
func TestTheTextFormSaysTheGatewaysAreClosed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RUNPOOL_STATE_DIR", dir)
	st, err := store.Open(dir, store.DefaultRetryBudget)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Tx(t.Context(), func(tx *store.Tx) error {
		return tx.SetSandboxPass(store.SandboxPass{
			At:    time.Now().Add(-90 * time.Second),
			Error: "host discovery: the probe could not run",
		})
	}); err != nil {
		t.Fatal(err)
	}
	st.Close()

	var out bytes.Buffer
	if err := runStatus(IO{Out: &out, Err: &bytes.Buffer{}}, false, ""); err != nil {
		t.Fatalf("status refused to answer: %v", err)
	}
	body := out.String()
	if !strings.Contains(body, "every gateway closed to all egress") {
		t.Errorf("the text form does not say the gateways are closed:\n%s", body)
	}
	if !strings.Contains(body, "the probe could not run") {
		t.Errorf("the text form does not say why they closed, which is what an operator "+
			"acts on:\n%s", body)
	}
	if !strings.Contains(body, "docs/runbook.md") {
		t.Errorf("the text form does not point anywhere, unlike every other condition it "+
			"reports at this severity:\n%s", body)
	}
}

// TestTheTextFormSaysThePolicyIsInForce: the other half. Silence would
// be indistinguishable from an instance whose rediscovery has stopped
// running altogether, which is its own condition.
func TestTheTextFormSaysThePolicyIsInForce(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RUNPOOL_STATE_DIR", dir)
	st, err := store.Open(dir, store.DefaultRetryBudget)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Tx(t.Context(), func(tx *store.Tx) error {
		return tx.SetSandboxPass(store.SandboxPass{At: time.Now()})
	}); err != nil {
		t.Fatal(err)
	}
	st.Close()

	var out bytes.Buffer
	if err := runStatus(IO{Out: &out, Err: &bytes.Buffer{}}, false, ""); err != nil {
		t.Fatalf("status refused to answer: %v", err)
	}
	if body := out.String(); !strings.Contains(body, "egress policy: in force") {
		t.Errorf("the text form says nothing about a policy that is in force, so an "+
			"operator cannot tell it from one whose passes stopped:\n%s", body)
	}
}
