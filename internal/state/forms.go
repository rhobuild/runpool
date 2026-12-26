// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import _ "embed"

//go:embed forms/000001.sql
var form1 string

// forms gives the text of each form of the store. The number of one is its
// place, from 1, and each moves forward what the one before it made. sqlc reads
// the same files, so the queries are written against these tables.
func forms() []string { return []string{form1} }
