// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/labels"
)

// large is a set of the profile large, for the group ci of an organization.
func large(change ...func(w *Wanted)) Wanted {
	w := Wanted{
		Place:   Place{Server: "github.com", Scope: address.Organization, Number: "O_1", URL: org},
		Group:   Group{Number: 2, Name: "ci"},
		Profile: "large", Architecture: labels.X64, Labels: []string{"large", "linux"}, Credential: "app",
	}
	for _, do := range change {
		do(&w)
	}
	return w
}

func inGroup(number int, name string) func(*Wanted) {
	return func(w *Wanted) { w.Group = Group{Number: number, Name: name} }
}

func at(number, url string) func(*Wanted) {
	return func(w *Wanted) { w.Place.Number, w.Place.URL = number, url }
}

func with(words ...string) func(*Wanted) {
	return func(w *Wanted) { w.Labels = words }
}

func called(profile string) func(*Wanted) {
	return func(w *Wanted) { w.Profile, w.Labels = profile, []string{profile} }
}

// row is a set that serves, unless it is in another state.
func row(id int64, w Wanted, state ...State) Row {
	w.Credential = ""
	r := Row{ID: id, Wanted: w, Name: fmt.Sprint("set-", id), Number: int(id), State: Serving}
	if len(state) > 0 {
		r.State = state[0]
	}
	return r
}

// TestCompare has a case for each thing that makes a set the same or another one. The plan is
// told by the profiles to make, and by the rows that stay and that go, each of these with how
// many have to serve before it.
func TestCompare(t *testing.T) {
	const url = "https://github.com/octo-org-2"
	for name, tc := range map[string]struct {
		wanted []Wanted
		rows   []Row
		want   string
	}{
		"nothing":                           {nil, nil, "make [], same [], retire []"},
		"a new one":                         {[]Wanted{large()}, nil, "make [large], same [], retire []"},
		"the same":                          {[]Wanted{large()}, []Row{row(1, large())}, "make [], same [1], retire []"},
		"the same labels otherwise written": {[]Wanted{large(with("Linux", "LARGE"))}, []Row{row(1, large())}, "make [], same [1], retire []"},
		"the place has another name":        {[]Wanted{large(at("O_1", url))}, []Row{row(1, large())}, "make [], same [1], retire []"},
		"the group has another name":        {[]Wanted{large(inGroup(2, "builds"))}, []Row{row(1, large())}, "make [], same [1], retire []"},
		"one that is refused":               {[]Wanted{large()}, []Row{row(1, large(), Refused)}, "make [], same [1], retire []"},
		"one that leaves already":           {[]Wanted{large()}, []Row{row(1, large(), Leaving)}, "make [large], same [], retire []"},
		"one that nobody wants":             {nil, []Row{row(1, large())}, "make [], same [], retire [1 after 0]"},
		"one of two profiles": {[]Wanted{large(called("small"))}, []Row{row(1, large()), row(2, large(called("small")))},
			"make [], same [2], retire [1 after 0]"},
		"a label more":    {[]Wanted{large(with("large", "linux", "java"))}, []Row{row(1, large())}, "make [large], same [], retire [1 after 1]"},
		"a label less":    {[]Wanted{large(with("large"))}, []Row{row(1, large())}, "make [large], same [], retire [1 after 1]"},
		"another group":   {[]Wanted{large(inGroup(3, "ci"))}, []Row{row(1, large())}, "make [large], same [], retire [1 after 1]"},
		"another machine": {[]Wanted{large()}, []Row{row(1, large(func(w *Wanted) { w.Architecture = labels.ARM64 }))}, "make [large], same [], retire [1 after 1]"},
		"another place under the old name": {[]Wanted{large(at("O_2", org))}, []Row{row(1, large())},
			"make [large], same [], retire [1 after 0]"},
		"one place by two addresses": {[]Wanted{large(), large(at("O_1", url))}, nil, "make [large], same [], retire []"},

		"the same number at another server": {[]Wanted{large(func(w *Wanted) { w.Place.Server = "ghes.example.com" })}, []Row{row(1, large())},
			"make [large], same [], retire [1 after 0]"},
		"the same number of a repository": {[]Wanted{large(func(w *Wanted) { w.Place.Scope = address.Repository })}, []Row{row(1, large())},
			"make [large], same [], retire [1 after 0]"},

		"a place that was not read":           {[]Wanted{large(at("", org))}, []Row{row(1, large())}, "make [], same [], retire [1 after 1]"},
		"a group that was not read":           {[]Wanted{large(inGroup(0, "ci"))}, []Row{row(1, large())}, "make [], same [], retire [1 after 1]"},
		"a new address that was not read":     {[]Wanted{large(at("", url))}, []Row{row(1, large())}, "make [], same [], retire [1 after 1]"},
		"one that left beside a place unread": {[]Wanted{large(called("small"), at("", org))}, []Row{row(1, large())}, "make [], same [], retire [1 after 0]"},
		"a place that left beside one unread": {[]Wanted{large(at("", url))}, []Row{row(1, large()), row(2, large(at("O_2", url)))},
			"make [], same [], retire [1 after 0 2 after 1]"},
		"a label more beside another entry": {[]Wanted{large(with("large"), inGroup(3, "release")), large(with("large"))}, []Row{row(1, large())},
			"make [large large], same [], retire [1 after 1]"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := told(Compare(tc.wanted, tc.rows)); got != tc.want {
				t.Errorf("the plan is\n%s; want\n%s", got, tc.want)
			}
		})
	}
}

func told(p Plan) string {
	var missing, same, retire []string
	for _, w := range p.Make {
		missing = append(missing, w.Profile)
	}
	for _, r := range p.Same {
		same = append(same, fmt.Sprint(r.ID))
	}
	for _, l := range p.Retire {
		retire = append(retire, fmt.Sprintf("%d after %d", l.ID, len(l.After)))
	}
	return fmt.Sprintf("make [%s], same [%s], retire [%s]", strings.Join(missing, " "), strings.Join(same, " "), strings.Join(retire, " "))
}

// TestCompareKeepsWhatIsNew: a set that stays, or that serves until another one does, is asked
// for by the names and the credential of the configuration, and not by those of its row.
func TestCompareKeepsWhatIsNew(t *testing.T) {
	const url = "https://github.com/octo-org-2"
	now := large(at("O_1", url), inGroup(2, "builds"), func(w *Wanted) { w.Credential = "token" })
	p := Compare([]Wanted{now}, []Row{row(1, large())})
	if len(p.Same) != 1 || p.Same[0].Place.URL != url || p.Same[0].Group.Name != "builds" || p.Same[0].Credential != "token" {
		t.Errorf("the set that stays is %+v", p.Same)
	}
	now.Labels = []string{"large"}
	elsewhere := large(at("", "https://github.com/octo-org-3"), func(w *Wanted) { w.Credential = "narrow" })
	p = Compare([]Wanted{elsewhere, now}, []Row{row(1, large())})
	if len(p.Retire) != 1 || p.Retire[0].Place.URL != url || p.Retire[0].Credential != "token" || !slices.Equal(p.Retire[0].Labels, large().Labels) {
		t.Errorf("the set that goes is %+v", p.Retire)
	}
}
