// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"testing"

	"github.com/rhobuild/runpool/v2/internal/legacy/config"
	"github.com/rhobuild/runpool/v2/internal/legacy/store"
)

// TestTheTwoRetryBudgetDefaultsAgree: a command of maintenance opens the store with the
// budget that the store names, since it reads no configuration. It is the one that a
// deployment gets when it sets none.
func TestTheTwoRetryBudgetDefaultsAgree(t *testing.T) {
	if store.DefaultRetryBudget != config.DefaultRetryBudget {
		t.Errorf("a command serves an attempt %d times, and the controller %d", store.DefaultRetryBudget, config.DefaultRetryBudget)
	}
}
