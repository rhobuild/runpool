// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package seam is where a test stands between the store and SQLite. Go lets
// nobody outside the folder of the store name what is here.
package seam

import "database/sql/driver"

// Between puts something in the place of the connections of a store. The one
// that is zero puts nothing. A field with a capital would let any package write
// one, as a struct with no name.
type Between struct {
	put func(driver.Connector) driver.Connector
}

// Put gives the one that puts what it is told to.
func Put(put func(driver.Connector) driver.Connector) Between { return Between{put} }

// Connector is what a store asks for its connections.
func (b Between) Connector(sqlite driver.Connector) driver.Connector {
	if b.put == nil {
		return sqlite
	}
	return b.put(sqlite)
}
