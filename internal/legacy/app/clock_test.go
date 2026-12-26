// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package app

import (
	"database/sql/driver"
	"time"

	"modernc.org/sqlite"
)

// The store writes the time of a row with SQLite's unixepoch(), which reads
// the computer's clock. A simulated clock begins in the year 2000, so the age
// of a lease was minus a quarter of a century there. Here a row has the time
// that the rest of the test has.
func init() {
	sqlite.MustRegisterScalarFunction("unixepoch", 0,
		func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
			return time.Now().Unix(), nil
		})
}
