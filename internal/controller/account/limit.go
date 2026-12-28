// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package account

import (
	"errors"
	"time"

	"github.com/rhobuild/runpool/v2/internal/causes"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/runners"
)

// limited marks an error by which GitHub asks to wait, with the longest time that it has. A limit
// asks for that also when it says no time, and any other answer when it says one.
func limited(err error) error {
	asks, longest := false, time.Duration(0)
	for _, e := range causes.All[*githubactions.Error](err) {
		asks = asks || e.RetryAfter > 0 || errors.Is(e, githubactions.ErrLimited)
		longest = max(longest, e.RetryAfter)
	}
	if !asks {
		return err
	}
	return &runners.Limited{For: longest, Err: err}
}
