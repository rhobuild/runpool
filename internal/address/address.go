// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package address reads the address of a target, which is a repository, an
// organization or an enterprise at a host that answers as GitHub does.
package address

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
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

// pages are first segments that GitHub keeps for pages of its own, where the page of
// an account would never show. So the list refuses no owner.
var pages = []string{"apps", "marketplace", "notifications", "organizations", "settings", "sponsors", "topics", "users"}

var (
	organizationName = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	// accountName is of an enterprise, or of a person whose account an enterprise
	// manages: GitHub ends that one with an underscore and a name of the enterprise.
	// It does not say which characters the name of an enterprise may have. Its site
	// knows no address of one with a dot, and takes an underscore.
	accountName    = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	repositoryName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	// hostName is a name or an address. In other letters a name has a second form,
	// which reaches the same server: a full stop of Chinese is a dot for Go's client.
	hostName = regexp.MustCompile(`^([a-z0-9_-]+(\.[a-z0-9_-]+)*|[0-9a-f:.]*:[0-9a-f:.]*)$`)
)

var (
	errForm = errors.New("it has to be https://<host>/<owner>, https://<host>/<owner>/<repository> or https://<host>/enterprises/<name>")
	errHost = errors.New("its host has to be an address or a name, in letters from a to z, digits, '-', '_' and single dots, with a port from 1 to 65535 or none")
)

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
	host, err := oneName(u)
	if err != nil {
		return Address{}, err
	}
	a, path, named := Address{Host: host}, "", organizationName
	switch {
	case len(segments) == 2 && first == "enterprises":
		a.Scope, a.Owner, path, named = Enterprise, segments[1], "enterprises/"+segments[1], accountName
	case len(segments) == 2 && first == "orgs": // what a browser shows
		a.Scope, a.Owner, path = Organization, segments[1], segments[1]
	case first == "enterprises" || first == "orgs": // no account has either name
		return Address{}, errForm
	case len(segments) == 1:
		a.Scope, a.Owner, path = Organization, segments[0], segments[0]
	case len(segments) == 2:
		name := strings.TrimSuffix(segments[1], ".git") // a clone has it, and GitHub's API does not take it
		if !repositoryName.MatchString(name) || name == "." || name == ".." {
			return Address{}, errForm
		}
		a.Scope, a.Owner, a.Repository, path, named = Repository, segments[0], name, segments[0]+"/"+name, accountName
	}
	if !named.MatchString(a.Owner) {
		return Address{}, errForm
	}
	a.URL = "https://" + a.Host + "/" + path
	return a, nil
}

// oneName gives a server its one name, since what it may be given goes by that name.
// It leaves out what makes no other server: the dot after a whole name, the port that
// https has by itself, and the www of github.com, for which GitHub's client asks the
// same API. An address of IP has the shortest of its forms. No server is refused for
// which one it is: only a call tells whether it answers as GitHub does.
func oneName(u *url.URL) (string, error) {
	name := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if one, err := netip.ParseAddr(name); err == nil {
		name = one.Unmap().String()
	}
	port, err := strconv.ParseUint(cmp.Or(u.Port(), "443"), 10, 16)
	if err != nil || port == 0 || !hostName.MatchString(name) {
		return "", errHost
	}
	switch {
	case name == "www.github.com":
		name = "github.com"
	case strings.Contains(name, ":"): // an address of IPv6
		name = "[" + name + "]"
	}
	if port == 443 {
		return name, nil
	}
	return fmt.Sprintf("%s:%d", name, port), nil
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
