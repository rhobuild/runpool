// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions_test

import (
	"errors"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestInvalidCredentialFailsClosed verifies that GitHub itself refuses a
// wrong credential, before any resource is created. Any other failure, such
// as a network that does not answer, is no evidence of it.
func TestInvalidCredentialFailsClosed(t *testing.T) {
	at := against(t).Repository
	at.Token = secret.Hide("runpool-ct-invalid-token")
	gh := newWrapper(t, at)

	_, _, err := gh.SetNamed(testCtx(t), 1, uniqueName(t))
	if !errors.Is(err, githubactions.ErrRefused) {
		t.Fatalf("an invalid token was answered with %v; want the credential refused", err)
	}
	t.Logf("refused: %v", err)
}
