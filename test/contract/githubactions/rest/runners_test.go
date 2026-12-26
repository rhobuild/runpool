// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest_test

import (
	"net/http"
	"strings"
	"testing"
)

// Nobody can remove a group whose number is not known.
func TestAGroupWithNoNumberIsAnError(t *testing.T) {
	if group, err := answering(t, http.StatusCreated, `{"name":"some"}`).NewGroup(t.Context(), "acme", "some", nil); err == nil || !strings.HasPrefix(err.Error(), "POST /orgs/{organization}/actions/runner-groups: ") {
		t.Errorf("it gave the group %d, %v", group, err)
	}
}
