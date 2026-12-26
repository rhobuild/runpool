// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest_test

import (
	"net/http"
	"testing"
)

// GitHub sends a large file with no content, and the digest of nothing would
// pass for that of a file that changed.
func TestAFileWithNoContentHasNoDigest(t *testing.T) {
	c := answering(t, http.StatusOK, `{"encoding":"none","content":"","size":2000000}`)
	digest, err := c.Digest(t.Context(), repository, "large")
	if err == nil || err.Error() != "GET /repos/{repository}/contents/{path}: the content of the file did not come in base64" {
		t.Errorf("it gave %q, %v", digest, err)
	}
}
