package githubactions_test

import (
	"testing"
)

// TestScaleSetSystemLabel verifies that the scale set the product makes
// receives the system label used by runs-on routing.
func TestScaleSetSystemLabel(t *testing.T) {
	at := against(t).Organization
	name := uniqueName(t)
	set := ensureSet(t, newWrapper(t, at), name)

	created, err := newClient(t, at).GetRunnerScaleSetByID(testCtx(t), set.ID)
	if err != nil {
		t.Fatalf("read back scale set %d: %v", set.ID, err)
	}
	if created == nil {
		t.Fatalf("scale set %d was created and cannot be read back", set.ID)
	}
	if len(created.Labels) != 1 || created.Labels[0].Type != "system" || created.Labels[0].Name != name {
		t.Errorf("labels = %+v; want exactly one system label named %q", created.Labels, name)
	}
}
