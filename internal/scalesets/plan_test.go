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
		Target:      Target{Server: "github.com", Scope: address.Organization, GitHubID: 201, URL: org},
		RunnerGroup: RunnerGroup{GitHubID: 2, Name: "ci"},
		Profile:     "large", Architecture: labels.X64, Labels: []string{"large", "linux"}, Credential: "app",
	}
	for _, do := range change {
		do(&w)
	}
	return w
}

func inGroup(githubID int, name string) func(*Wanted) {
	return func(w *Wanted) { w.RunnerGroup = RunnerGroup{GitHubID: githubID, Name: name} }
}

func at(githubID int64, url string) func(*Wanted) {
	return func(w *Wanted) { w.Target.GitHubID, w.Target.URL = githubID, url }
}

func inEnterprise(slug string) func(*Wanted) {
	return func(w *Wanted) {
		w.Target = Target{Server: "github.com", Scope: address.Enterprise, EnterpriseSlug: slug, URL: "https://github.com/enterprises/" + slug}
	}
}

func with(words ...string) func(*Wanted) {
	return func(w *Wanted) { w.Labels = words }
}

func called(profile string) func(*Wanted) {
	return func(w *Wanted) { w.Profile, w.Labels = profile, []string{profile} }
}

// row is a set that serves, unless it is in another state.
func row(id int64, w Wanted, state ...State) Row {
	w.Credential, w.CacheVolume = "", false
	r := Row{ID: id, Wanted: w, Name: fmt.Sprint("set-", id), GitHubID: int(id), State: Serving}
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
		"the target has another name":       {[]Wanted{large(at(201, url))}, []Row{row(1, large())}, "make [], same [1], retire []"},
		"the group has another name":        {[]Wanted{large(inGroup(2, "builds"))}, []Row{row(1, large())}, "make [], same [1], retire []"},
		"one that failed":                   {[]Wanted{large()}, []Row{row(1, large(), Failed)}, "make [], same [1], retire []"},
		"one that is retiring already":      {[]Wanted{large()}, []Row{row(1, large(), Retiring)}, "make [large], same [], retire []"},
		"one that nobody wants":             {nil, []Row{row(1, large())}, "make [], same [], retire [1 after 0]"},
		"one of two profiles": {[]Wanted{large(called("small"))}, []Row{row(1, large()), row(2, large(called("small")))},
			"make [], same [2], retire [1 after 0]"},
		"a label more":    {[]Wanted{large(with("large", "linux", "java"))}, []Row{row(1, large())}, "make [large], same [], retire [1 after 1]"},
		"a label less":    {[]Wanted{large(with("large"))}, []Row{row(1, large())}, "make [large], same [], retire [1 after 1]"},
		"another group":   {[]Wanted{large(inGroup(3, "ci"))}, []Row{row(1, large())}, "make [large], same [], retire [1 after 1]"},
		"another machine": {[]Wanted{large()}, []Row{row(1, large(func(w *Wanted) { w.Architecture = labels.ARM64 }))}, "make [large], same [], retire [1 after 1]"},
		"another target under the old name": {[]Wanted{large(at(202, org))}, []Row{row(1, large())},
			"make [large], same [], retire [1 after 0]"},
		"one target by two addresses": {[]Wanted{large(), large(at(201, url))}, nil, "make [large], same [], retire []"},

		"an enterprise in other capitals": {[]Wanted{large(inEnterprise("Octo"))}, []Row{row(1, large(inEnterprise("octo")))},
			"make [], same [1], retire []"},
		"another enterprise": {[]Wanted{large(inEnterprise("octo"))}, []Row{row(1, large(inEnterprise("other")))},
			"make [large], same [], retire [1 after 0]"},
		"the same id at another server": {[]Wanted{large(func(w *Wanted) { w.Target.Server = "ghes.example.com" })}, []Row{row(1, large())},
			"make [large], same [], retire [1 after 0]"},
		"the same id of a repository": {[]Wanted{large(func(w *Wanted) { w.Target.Scope = address.Repository })}, []Row{row(1, large())},
			"make [large], same [], retire [1 after 0]"},

		"a target that was not read":                   {[]Wanted{large(at(0, org))}, []Row{row(1, large())}, "make [], same [], retire [1 after 1]"},
		"a group that was not read":                    {[]Wanted{large(inGroup(0, "ci"))}, []Row{row(1, large())}, "make [], same [], retire [1 after 1]"},
		"a new address that was not read":              {[]Wanted{large(at(0, url))}, []Row{row(1, large())}, "make [], same [], retire [1 after 1]"},
		"one that nobody wants beside a target unread": {[]Wanted{large(called("small"), at(0, org))}, []Row{row(1, large())}, "make [], same [], retire [1 after 0]"},
		"a target that nobody wants beside one unread": {[]Wanted{large(at(0, url))}, []Row{row(1, large()), row(2, large(at(202, url)))},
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
// for by the names and the credential of the configuration, and not by those of its row, and its
// jobs get a cache volume when the configuration says so of its target.
func TestCompareKeepsWhatIsNew(t *testing.T) {
	const url = "https://github.com/octo-org-2"
	now := large(at(201, url), inGroup(2, "builds"), func(w *Wanted) { w.Credential, w.CacheVolume = "token", true })
	p := Compare([]Wanted{now}, []Row{row(1, large())})
	if len(p.Same) != 1 || p.Same[0].Target.URL != url || p.Same[0].RunnerGroup.Name != "builds" || p.Same[0].Credential != "token" || !p.Same[0].CacheVolume {
		t.Errorf("the set that stays is %+v", p.Same)
	}
	now.Labels = []string{"large"}
	elsewhere := large(at(0, "https://github.com/octo-org-3"), func(w *Wanted) { w.Credential, w.CacheVolume = "narrow", true })
	p = Compare([]Wanted{elsewhere, now}, []Row{row(1, large())})
	if len(p.Retire) != 1 || p.Retire[0].Target.URL != url || p.Retire[0].Credential != "token" || !p.Retire[0].CacheVolume || !slices.Equal(p.Retire[0].Labels, large().Labels) {
		t.Errorf("the set that goes is %+v", p.Retire)
	}
	// Another profile of the same target has its own, and says nothing for this one.
	beside := large(called("small"), func(w *Wanted) { w.Credential = "narrow" })
	p = Compare([]Wanted{beside, now}, []Row{row(1, large())})
	if len(p.Retire) != 1 || p.Retire[0].Credential != "token" || !p.Retire[0].CacheVolume {
		t.Errorf("beside another profile the set that goes is %+v", p.Retire)
	}
	p = Compare([]Wanted{elsewhere}, []Row{row(1, large())})
	if len(p.Retire) != 1 || p.Retire[0].Credential != "narrow" || p.Retire[0].CacheVolume {
		t.Errorf("by an address that only may be its own the set is %+v", p.Retire)
	}
}

// TestWhoMayGetAJob of a repository that asks for one label. A name that only begins as that of its owner is of
// another one.
func TestWhoMayGetAJob(t *testing.T) {
	of := Target{Server: "github.com", Scope: address.Repository, GitHubID: 101, URL: org + "/one"}
	for name, tc := range map[string]struct {
		set  Wanted
		gets bool
	}{
		"of the repository by another name": {large(func(w *Wanted) { w.Target = of; w.Target.URL = org + "/two" }), true},
		"of another repository":             {large(func(w *Wanted) { w.Target = of; w.Target.GitHubID = 102 }), false},
		"of its organization":               {large(at(201, "https://github.com/Octo-Org")), true},
		"of another organization":           {large(at(202, "https://github.com/octo")), false},
		"of an enterprise":                  {large(inEnterprise("octo")), true},
		"of an enterprise elsewhere":        {large(inEnterprise("octo"), func(w *Wanted) { w.Target.Server = "ghes.example.com" }), false},
		"with other labels":                 {large(with("large", "java")), false},
	} {
		if tc.set.MayGet("linux", of) != tc.gets {
			t.Errorf("a set %s gets it: %t", name, !tc.gets)
		}
	}
}
