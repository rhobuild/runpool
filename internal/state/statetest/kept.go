// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package statetest

import (
	"database/sql/driver"
	"errors"
	"strings"
)

// statement is one that SQLite has read, and runs as often as it is asked.
type statement interface {
	driver.Stmt
	driver.StmtExecContext
	driver.StmtQueryContext
}

// takes gives a statement of the store as SQLite has read it before, or has it read now. Those are a few
// dozen, a test asks each of them thousands of times, and to read one takes longer than to run it. It is
// nil for any other, as those that make the tables, for one that is running, and for one that SQLite does
// not take: whoever asks then hears why in the way that he does with no test.
func (c *conn) takes(query string) statement {
	if !strings.HasPrefix(query, "-- name: ") && query != "PRAGMA user_version" {
		return nil
	}
	is, known := c.kept[query]
	if !known {
		read, err := c.connection.Prepare(query)
		if err == nil {
			is = read.(statement)
		}
	}
	c.kept[query] = nil
	return is
}

// keeps has one back that ran.
func (c *conn) keeps(query string, s statement) { c.kept[query] = s }

// Close ends the statements first, which SQLite would keep in memory otherwise.
func (c *conn) Close() error {
	var failed []error
	for _, s := range c.kept {
		if s != nil {
			failed = append(failed, s.Close())
		}
	}
	return errors.Join(append(failed, c.connection.Close())...)
}
