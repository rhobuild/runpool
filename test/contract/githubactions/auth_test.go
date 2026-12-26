package githubactions_test

import (
	"errors"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
)

// TestInvalidCredentialFailsClosed verifies that GitHub itself refuses a
// wrong credential, before any resource is created. Any other failure, such
// as a network that does not answer, is no evidence of it.
func TestInvalidCredentialFailsClosed(t *testing.T) {
	url, _ := target(t, envRepoURL, envRepoToken)
	gh := newWrapper(t, url, "runpool-ct-invalid-token")

	_, err := gh.RunnerGroupID(testCtx(t), "")
	if !errors.Is(err, githubactions.ErrRefused) {
		t.Fatalf("an invalid token was answered with %v; want the credential refused", err)
	}
	t.Logf("refused: %v", err)
}
