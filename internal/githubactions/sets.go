// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/labels"
)

// Set is a scale set as GitHub tells of it, whoever made it.
type Set struct {
	ID, Group int
	Name      string
	Labels    []string
	Made      time.Time // zero when GitHub does not say
	// Updates says that its runners may update themselves, and then they would not stay
	// those of the image. MakeSet refuses it, and who finds a set by its name has to look.
	Updates bool
	// Assigned is how many jobs it has, when it is Counted. Only SetByID counts them,
	// also while the set announces zero. A job that waits is not among them.
	Assigned int
	Counted  bool
}

// MakeSet makes a scale set with these labels, by one request, and compares what came
// of it. A set that is given with an error is at GitHub and is not the one that was
// asked for, so its caller deletes it: ErrLabelsDropped is one of those errors. With any
// other error there may be a set all the same, which SetNamed finds, unless its Status is
// from 400 to 499: then GitHub refused to make it.
func (c *Client) MakeSet(ctx context.Context, group int, name string, asked []string) (Set, error) {
	op := fmt.Sprintf("create scale set %q", name)
	if len(asked) == 0 {
		// The client below would ask for the name of the set as its label, and say nothing.
		return Set{}, &Error{Op: op, Words: "it was given no label", kind: ErrFailed}
	}
	wanted := &scaleset.RunnerScaleSet{Name: name, RunnerGroupID: group, RunnerSetting: scaleset.RunnerSetting{DisableUpdate: true}}
	for _, label := range asked {
		wanted.Labels = append(wanted.Labels, scaleset.Label{Name: label})
	}
	set, err := ask(ctx, op, creating, func(ctx context.Context) (*Set, error) {
		return setOf(c.c.CreateRunnerScaleSet(ctx, wanted))
	})
	switch {
	case err != nil:
		return Set{}, err
	case !same(set.Labels, asked):
		return *set, &Error{Op: op, Words: differ(set.Labels, asked), kind: ErrLabelsDropped}
	case set.Updates:
		return *set, &Error{Op: op, Words: "its runners may update themselves", kind: ErrFailed}
	}
	return *set, nil
}

// same reports whether two lists are the same labels for GitHub, whatever their order
// and their case. A list with nothing in it is like no other.
func same(a, b []string) bool {
	return labels.Set{Labels: a}.Holds(b) && labels.Set{Labels: b}.Holds(a)
}

// differ says both lists. The first leaves to the other half of the room of an error.
func differ(has, asked []string) string {
	return words(fmt.Sprintf("it has %.85s, and was asked for %s",
		cmp.Or(strings.Join(has, ", "), "none"), strings.Join(asked, ", ")), "")
}

// SetNamed gives the scale set of a runner group that has a name, and says whether there
// is one.
func (c *Client) SetNamed(ctx context.Context, group int, name string) (Set, bool, error) {
	return found(ask(ctx, fmt.Sprintf("find scale set %q", name), repeating, func(ctx context.Context) (*Set, error) {
		said, err := c.c.GetRunnerScaleSet(ctx, group, name)
		if err != nil || said != nil {
			return setOf(said, err)
		}
		if !lastOf(ctx).counts(0) {
			return nil, lacking("count")
		}
		return nil, nil
	}))
}

// SetByID gives a scale set by its number, with how many jobs it has, and says whether
// there is one.
func (c *Client) SetByID(ctx context.Context, id int) (Set, bool, error) {
	return found(ask(ctx, fmt.Sprintf("read scale set %d", id), repeating, func(ctx context.Context) (*Set, error) {
		said, err := c.c.GetRunnerScaleSetByID(ctx, id)
		if err != nil && lastOf(ctx).noSet() {
			return nil, nil
		}
		set, err := setOf(said, err)
		if err == nil {
			set.Assigned, set.Counted = lastOf(ctx).assigned()
		}
		return set, err
	}))
}

// SetsOf gives the scale sets of a runner group, whoever made them, or none of them when
// the answer does not hold as many as it says, or one of them is incomplete.
func (c *Client) SetsOf(ctx context.Context, group int) ([]Set, error) {
	return ask(ctx, fmt.Sprintf("list the scale sets of runner group %d", group), repeating, func(ctx context.Context) ([]Set, error) {
		all, err := c.c.ListRunnerScaleSets(ctx, group)
		if err != nil {
			return nil, err
		}
		if !lastOf(ctx).counts(len(all)) {
			return nil, lacking("count, or not as many sets")
		}
		list := make([]Set, len(all))
		for i := range all {
			set, err := setOf(&all[i], nil)
			if err != nil {
				return nil, err
			}
			list[i] = *set
		}
		return list, nil
	})
}

// setOf reads what the client gives, and refuses a set that lacks what tells it from
// every other one.
func setOf(said *scaleset.RunnerScaleSet, err error) (*Set, error) {
	if err != nil {
		return nil, err
	}
	if said == nil || said.ID == 0 || said.Name == "" || said.RunnerGroupID == 0 {
		return nil, lacking("id, no name or no group")
	}
	set := &Set{ID: said.ID, Group: said.RunnerGroupID, Name: said.Name, Made: said.CreatedOn, Updates: !said.RunnerSetting.DisableUpdate}
	for _, label := range said.Labels {
		set.Labels = append(set.Labels, label.Name)
	}
	return set, nil
}

// found is the answer of a search, whose set is nil when there is none.
func found(set *Set, err error) (Set, bool, error) {
	if err != nil || set == nil {
		return Set{}, false, err
	}
	return *set, true, nil
}
