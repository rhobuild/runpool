package githubcontract

import (
	"testing"
)

// TestInvalidCredentialFailsClosed verifies that GitHub itself refuses a
// wrong credential, before any resource is created. Any other failure, such
// as a network that does not answer, is no evidence of it.
func TestInvalidCredentialFailsClosed(t *testing.T) {
	url, _ := target(t, envRepoURL, envRepoToken)
	gh := newWrapper(t, url, "runpool-ct-invalid-token")

	_, err := gh.RunnerGroupID(testCtx(t), "")
	if !hasStatus(err, "401") {
		t.Fatalf("an invalid token was answered with %v; want GitHub's 401", err)
	}
	t.Logf("refused: %v", err)
}
