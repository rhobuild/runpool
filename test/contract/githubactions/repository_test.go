package githubactions_test

import (
	"testing"
)

// TestRepositoryScaleSetAndJitRunner covers the repository scope — the
// only scope allowed to bind a persistent cache — through the
// production wrapper, including the JIT provisioning flow: generating a
// JIT config registers a runner that never started, which must be
// findable by name and removable — exactly what failure cleanup relies
// on.
func TestRepositoryScaleSetAndJitRunner(t *testing.T) {
	url, token := target(t, envRepoURL, envRepoToken)
	gh := newWrapper(t, url, token)
	upstream := newClient(t, url, token)

	name := uniqueName(t)
	created := ensureSet(t, gh, name)
	t.Logf("created repository scale set: id=%d group=%d", created.ID, created.GroupID)

	runnerName := name + "-r1"
	jit, err := gh.GenerateJITConfig(testCtx(t), created.ID, runnerName, "_work")
	if err != nil {
		t.Fatalf("generate jit config: %v", err)
	}
	if jit.RunnerName != runnerName || jit.RunnerID == 0 || jit.Encoded.IsZero() {
		t.Fatalf("jit config incomplete: id=%d name=%q, with a credential = %t", jit.RunnerID, jit.RunnerName, !jit.Encoded.IsZero())
	}
	t.Logf("jit runner registered: id=%d name=%q (never started)", jit.RunnerID, jit.RunnerName)

	runner, err := upstream.GetRunnerByName(testCtx(t), runnerName)
	if err != nil || runner == nil || runner.ID != jit.RunnerID {
		t.Fatalf("runner by name = %+v, %v; want id %d", runner, err, jit.RunnerID)
	}

	if err := gh.RemoveRunner(testCtx(t), jit.RunnerID); err != nil {
		t.Fatalf("remove never-started jit runner: %v", err)
	}
	if runner, err := upstream.GetRunnerByName(testCtx(t), runnerName); err != nil || runner != nil {
		t.Fatalf("after removal: runner by name = %+v, %v; want none", runner, err)
	}
}
