// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	address  = "internal/address/address.go"
	oneForm  = "TestAnAddressIsReadInItsOneForm"
	noTarget = "TestWhatNamesNoTargetIsRefused"
)

func init() { List = append(List, addresses...) }

// addresses is what would send a credential to another place than the one that
// was written, or leave a target with nobody.
var addresses = []Fault{
	{
		Name: "a credential goes to GitHub with nothing that hides it",
		File: address,
		Old:  `	case u.Scheme != "https":`,
		New:  "	case false:",
		Test: noTarget,
	},
	{
		Name: "what an address asks for beside its target is dropped without a word",
		File: address,
		Old:  `	case u.RawQuery != "" || u.Fragment != "":`,
		New:  "	case false:",
		Test: noTarget,
	},
	{
		Name: "a page of GitHub is an owner whose runners nobody finds",
		File: address,
		Old:  "slices.Contains(pages, first)",
		New:  "slices.Contains(pages, raw)",
		Test: noTarget,
	},
	{
		Name: "an address that names nobody passes",
		File: address,
		Old:  "	if !named.MatchString(a.Owner) {",
		New:  "	if named == nil {",
		Test: noTarget,
	},
	{
		Name: "one host in two cases is two hosts",
		File: address,
		Old:  "strings.ToLower(u.Host)",
		New:  "u.Host",
		Test: oneForm,
	},
	{
		Name: "a server that is written with its port is another server",
		File: address,
		Old:  `strings.TrimSuffix(strings.TrimSuffix(host, ":443"), ":")`,
		New:  "strings.TrimSuffix(host, \":\")",
		Test: oneForm,
	},
	{
		Name: "GitHub has two servers, one of them with www",
		File: address,
		Old:  `if host == "www.github.com" {`,
		New:  `if host == "" {`,
		Test: oneForm,
	},
	{
		Name: "the address of an organization is read as a repository of nobody",
		File: address,
		Old: `	case len(segments) == 2 && first == "orgs": // what a browser shows
		a.Scope, a.Owner, path = Organization, segments[1], segments[1]
	case first == "enterprises" || first == "orgs": // no account has either name
		return Address{}, errForm
`,
		Test: oneForm,
	},
	{
		Name: "the address of a clone names a repository that is not there",
		File: address,
		Old:  `strings.TrimSuffix(segments[1], ".git")`,
		New:  "segments[1]",
		Test: oneForm,
	},
	{
		Name: "the client of GitHub takes an enterprise for an organization",
		File: address,
		Old:  `"enterprises/"+segments[1]`,
		New:  "segments[1]",
		Test: "TestTheClientOfGitHubReadsAnAddressAsWeDo",
		In:   "internal/githubactions",
	},
	{
		Name: "a host whose name has that of GitHub in it is taken for GitHub's",
		File: address,
		Old:  `strings.HasSuffix(host, ".ghe.com")`,
		New:  `strings.Contains(host, "ghe.com")`,
		Test: "TestWhichHostsGitHubRuns",
	},
	{
		Name: "nothing says at which host a credential is used",
		File: "internal/config/types.go",
		Old:  "Host: a.Host, ",
		Test: "TestParseTargetURL",
	},
}
