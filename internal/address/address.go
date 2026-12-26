// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package address reads the address of a target, which is a repository, an
// organization or an enterprise at a host that answers as GitHub does.
package address

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Scope is what an address names.
type Scope string

const (
	Repository   Scope = "repository"
	Organization Scope = "organization"
	// Enterprise is a whole enterprise and not one of its organizations. GitHub
	// registers its runners by another call than those of the other two.
	Enterprise Scope = "enterprise"
)

// Address is an address that was read.
type Address struct {
	Scope Scope
	// Host is the one name of its server here, in lower case. Whether it answers
	// as GitHub does is not known: an Enterprise Server may have any name, and
	// only a call tells.
	Host string
	// Owner is the person, the organization or the enterprise.
	Owner string
	// Repository is empty for the other two scopes.
	Repository string
	// URL is the one form of the address, whatever it was written as. Names keep
	// their case, which GitHub does not look at.
	URL string
}

// pages are first segments that GitHub keeps for pages of its own. Its API
// answers that no account has any of them, so the list refuses no owner.
var pages = []string{"apps", "marketplace", "notifications", "settings", "sponsors", "topics"}

var (
	ownerName      = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	repositoryName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	// GitHub does not say which characters the name of an enterprise may have.
	// Its site knows no address of one with a dot, and takes an underscore.
	enterpriseName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

var errForm = errors.New("it has to be https://<host>/<owner>, https://<host>/<owner>/<repository> or https://<host>/enterprises/<name>")

// Parse reads an address as a browser or a clone shows it. Its error says what
// is wrong and never repeats what was written, since that may hold a password.
// All that it names is a page of the list.
func Parse(raw string) (Address, error) {
	u, err := url.Parse(raw)
	switch {
	case err != nil: // its text has the address
		return Address{}, errors.New("it cannot be read as a URL")
	case u.User != nil:
		return Address{}, errors.New("it has a user in it, and a credential has a place of its own")
	case u.Scheme != "https":
		return Address{}, errors.New("its scheme has to be https")
	case u.Host == "":
		return Address{}, errors.New("it has no host")
	case u.RawQuery != "" || u.Fragment != "":
		return Address{}, errors.New("it has a query or a fragment, which name no target")
	}
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	first := strings.ToLower(segments[0])
	if slices.Contains(pages, first) {
		return Address{}, fmt.Errorf("%q is a reserved route of GitHub and not an owner", first)
	}
	a, path, named := Address{Host: oneName(strings.ToLower(u.Host))}, "", ownerName
	switch {
	case len(segments) == 2 && first == "enterprises":
		a.Scope, a.Owner, path, named = Enterprise, segments[1], "enterprises/"+segments[1], enterpriseName
	case len(segments) == 2 && first == "orgs": // what a browser shows
		a.Scope, a.Owner, path = Organization, segments[1], segments[1]
	case first == "enterprises" || first == "orgs": // no account has either name
		return Address{}, errForm
	case len(segments) == 1:
		a.Scope, a.Owner, path = Organization, segments[0], segments[0]
	case len(segments) == 2:
		name := strings.TrimSuffix(segments[1], ".git") // a clone has it, and GitHub's API does not take it
		if !repositoryName.MatchString(name) {
			return Address{}, errForm
		}
		a.Scope, a.Owner, a.Repository, path = Repository, segments[0], name, segments[0]+"/"+name
	}
	if !named.MatchString(a.Owner) {
		return Address{}, errForm
	}
	a.URL = "https://" + a.Host + "/" + path
	return a, nil
}

// oneName leaves out of a host what makes no other server of it: the port that
// https has by itself, and the www of github.com, for which GitHub's client asks
// the same API.
func oneName(host string) string {
	host = strings.TrimSuffix(strings.TrimSuffix(host, ":443"), ":")
	if host == "www.github.com" {
		return "github.com"
	}
	return host
}

// GitHubRuns reports whether GitHub itself runs a host: its public site, or a
// domain that it keeps for one enterprise. Any other is an Enterprise Server of
// somebody else. GitHub's client decides the same by itself, to know where the
// API of a host is, and a test of the adapter compares the two.
func GitHubRuns(host string) bool {
	host = strings.ToLower(host)
	switch host {
	case "github.com", "www.github.com", "github.localhost":
		return true
	}
	return strings.HasSuffix(host, ".ghe.com")
}
