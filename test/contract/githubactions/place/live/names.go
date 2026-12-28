// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// Names is what GitHub calls the organization where an App is installed and its three
// repositories. It is the one that knows them, so it is also the one that hides them.
type Names struct {
	installation int64
	names        map[place.Address]string // as GitHub's addresses have them
	numbers      map[place.Address]int64  // of the repositories

	leads map[string]string // what each text that leads to the place is, by its small letters
	whole *regexp.Regexp    // any of those texts, but for the numbers
	begun *regexp.Regexp    // the beginning of any of them, where a text that was cut ends
}

// Find asks an App, which has this id, where it is installed. So no environment has to name the
// place, and each name that a program has is one that Public hides.
func Find(ctx context.Context, id string, app *rest.App) (Names, error) {
	here, err := app.Installation(ctx)
	if err != nil {
		return Names{}, err
	}
	names, known, err := addresses(here)
	if err != nil {
		return Names{}, err
	}
	n := Names{installation: here.ID, names: names, numbers: map[place.Address]int64{},
		leads: map[string]string{strings.ToLower(id): "app", strconv.FormatInt(here.ID, 10): "installation"}}
	for at, name := range names {
		if at != place.Organization {
			n.numbers[at] = known[at].ID
		}
		// The name of a repository may come without the one of the organization, and in a trial of
		// a change of name with either of the two that it has.
		for _, text := range []string{name, settled(name), path.Base(name), path.Base(settled(name)), known[at].Node, strconv.FormatInt(known[at].ID, 10)} {
			n.leads[strings.ToLower(text)] = string(at)
		}
	}
	whole := slices.Collect(maps.Keys(n.leads))
	var begun []string
	for _, text := range whole {
		for end := shortest; end < len(text); end++ {
			if one := text[:end]; n.leads[one] == "" && text[end-1] != '/' {
				n.leads[one], begun = part, append(begun, one)
			}
		}
	}
	n.whole, n.begun = anyOf(whole, "", ""), anyOf(begun, `(\b|%2f)`, `([^\w/-]|$)`)
	return n, nil
}

// part is what the beginning of a name, of an id or of a node is. The product says the first
// bytes of what GitHub answered, and they may end in the middle of one. One of fewer letters
// than shortest tells nothing.
const (
	part     = "part of a name"
	shortest = 5
)

// anyOf finds each of these texts between what is before and after, in letters of any size since
// GitHub takes them so. The longest go first, because the name of a repository begins with that
// of the organization. A number is not among them: Public looks for it whole.
func anyOf(texts []string, before, after string) *regexp.Regexp {
	slices.SortFunc(texts, func(a, b string) int { return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a, b)) })
	var quoted []string
	for _, text := range texts {
		if number.FindString(text) != text {
			quoted = append(quoted, regexp.QuoteMeta(text))
		}
	}
	return regexp.MustCompile("(?i)" + before + "(" + strings.Join(quoted, "|") + ")" + after)
}

// addresses knows each repository by the letter that ends its name. The order of
// the names would say the same until another repository enters, and then would
// give a wrong one in silence.
func addresses(here rest.Installation) (map[place.Address]string, map[place.Address]rest.Known, error) {
	names := map[place.Address]string{place.Organization: here.Account}
	known := map[place.Address]rest.Known{place.Organization: here.Known}
	for name, one := range here.Repositories {
		for ending, at := range map[string]place.Address{"-a": place.RepositoryA, "-b": place.RepositoryB, "-c": place.RepositoryC} {
			if strings.HasSuffix(settled(string(name)), ending) {
				names[at], known[at] = string(name), one
			}
		}
	}
	if len(names) != 4 || len(here.Repositories) != 3 {
		return nil, nil, fmt.Errorf("the App reaches %d repositories; it has to reach three, whose names end in -a, -b and -c", len(here.Repositories))
	}
	return names, known, nil
}

// settled is the name of a repository without the ending that a trial of a change of name may
// have left behind.
func settled(name string) string { return strings.TrimSuffix(name, "-renamed") }

// Repository is a repository as GitHub's REST API names it.
func (n *Names) Repository(at place.Address) rest.Repository { return rest.Repository(n.names[at]) }

// Target is an address as a controller names it: its URL and the number of the
// installation of the App. Neither goes to a public log.
func (n *Names) Target(at place.Address) (url string, installation int64) {
	return "https://github.com/" + n.names[at], n.installation
}

var (
	// query is what follows the path of an address. The client of the scale sets leaves
	// it out of its errors, and a connection that fails tells it all the same.
	query  = regexp.MustCompile(`(https?://[^\s"?]*)\?[^\s"]*`)
	number = regexp.MustCompile(`[0-9]+`)
)

// Public takes out of a text all that leads to the place, and leaves there what each thing is,
// so that one repository is still told from another. Of an address it leaves no query, which is
// GitHub's and may hold anything.
//
// The ids of the organization and of a repository leave as their names do: api.github.com gives
// the name of what is public to anybody who asks for /user/ID or /repositories/ID, or for its
// node. Those of the App and of its installation say whose App it is. The number of a run, of a
// scale set, of a runner or of a message stays. GitHub looks for each one only below a name or
// with a credential, and whoever reads a log follows by them what happened.
//
// A word that is the beginning of one of them leaves too, since it may be a name that was cut.
// It stays when a letter, a digit, an underscore, a dash or a slash goes on after it, which
// nothing writes right after a cut. When a name begins with a common word, that costs the log
// the word. A name that was shown cannot be taken back.
func (n *Names) Public(text string) string {
	shown := func(found string) string {
		if is := n.leads[strings.ToLower(found)]; is != "" {
			return "(" + is + ")"
		}
		return found
	}
	text = n.begun.ReplaceAllString(query.ReplaceAllString(text, "$1"), "$1("+part+")$3")
	return number.ReplaceAllStringFunc(n.whole.ReplaceAllStringFunc(text, shown), shown)
}
