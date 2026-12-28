// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/labels"
)

// use holds the names of a list against the fields that name one of them: a name that
// nobody has is an error, and so is an item that nobody uses.
type use struct {
	judge
	names, named []document.Value
	// allNames and allNamed say that none of either is missing or was refused. Only
	// then is it known that nobody has a name, or that nobody uses an item.
	allNames, allNamed bool
}

func (j judge) uses(list string, items int) *use {
	u := &use{judge: j, allNames: items > 0, allNamed: len(j.Targets) > 0}
	for i := range items {
		name, is := j.once(item(list, i) + ".name")
		if is {
			u.names = append(u.names, name)
		}
		u.allNames = u.allNames && is
	}
	return u
}

// by adds the fields that name one, and whether they are all that there are.
func (u *use) by(all bool, named ...document.Value) {
	u.named, u.allNamed = append(u.named, named...), u.allNamed && all
}

// tell takes a name with other capitals for the same one that is written wrong, and
// not for one that nobody has.
func (u *use) tell(unknown, unused string) {
	exact, folded, used := map[string]bool{}, map[string]document.Value{}, map[string]bool{}
	for _, name := range u.names {
		exact[name.Text()] = true
		folded[labels.Fold(name.Text())] = name
	}
	for _, v := range u.named {
		used[labels.Fold(v.Text())] = true
		switch name, is := folded[labels.Fold(v.Text())]; {
		case exact[v.Text()]:
		case is:
			u.wrong(v, "line %d has this name with other capitals: write it as it is there", name.Place.Line)
		case u.allNames:
			u.wrong(v, "%s", unknown)
		}
	}
	for _, name := range u.names {
		if u.allNamed && !used[labels.Fold(name.Text())] {
			u.wrong(name, "%s", unused)
		}
	}
}
