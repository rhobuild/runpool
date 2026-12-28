// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package causes finds errors inside of another one.
package causes

// All gives each error of a type in one that may wrap others and join several, in the order in
// which errors.AsType looks for them. That one gives the first alone.
func All[E error](err error) (all []E) {
	if one, is := any(err).(E); is {
		all = append(all, one)
	}
	if wraps, is := err.(interface{ Unwrap() error }); is {
		all = append(all, All[E](wraps.Unwrap())...)
	}
	if joins, is := err.(interface{ Unwrap() []error }); is {
		for _, one := range joins.Unwrap() {
			all = append(all, All[E](one)...)
		}
	}
	return all
}
