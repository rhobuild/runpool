// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

// ErrUndone and Numbers are for the tests that stand outside, since what they
// use imports this package.
var ErrUndone = errUndone

// Numbers reads the numbers up to one, each in a row.
func (v *View) Numbers(last int) (read []int, err error) {
	rows, err := v.tx.QueryContext(v.ctx, "WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?) SELECT i FROM n", last)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var i int
		if err := rows.Scan(&i); err != nil {
			return read, err
		}
		read = append(read, i)
	}
	return read, rows.Err()
}
