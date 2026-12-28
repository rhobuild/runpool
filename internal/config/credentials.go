// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/labels"
)

const longestSlug = 64

var slugForm = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// slug takes the name of a credential, which stands in the log and in the store.
func slug(text string) (string, error) {
	if !slugForm.MatchString(text) || len(text) > longestSlug {
		return "", fmt.Errorf("it has to be small letters from a to z and digits, with single hyphens between them, at most %d in all", longestSlug)
	}
	return text, nil
}

// What Linux takes of a path, without the byte that ends it, and of each name in it.
const (
	longestPath = 4095
	longestName = 255
)

// tooLong refuses a path that Linux would not take, wherever it begins.
func tooLong(path string) error {
	switch {
	case len(path) > longestPath:
		return fmt.Errorf("it has more than %d bytes, and Linux takes no longer path", longestPath)
	case slices.ContainsFunc(strings.Split(path, "/"), func(name string) bool { return len(name) > longestName }):
		return fmt.Errorf("a name in it has more than %d bytes, and Linux takes no longer one", longestName)
	}
	return nil
}

// wholePath takes the path of a file, from the root on. One that begins elsewhere
// depends on the folder where the program was started, and is what a secret looks
// like that somebody wrote in the place of its file.
func wholePath(text string) (string, error) {
	if _, err := asWritten(text); err != nil {
		return "", err
	}
	if err := tooLong(text); err != nil {
		return "", err
	}
	if !path.IsAbs(text) || path.Clean(text) != text || text == "/" {
		return "", errors.New("it has to be the whole path of a file, which begins with / and has no // and no . or .. in it")
	}
	return text, nil
}

// accountName takes a user of a registry, which reads the password after the first
// colon (RFC 7617).
func accountName(text string) (string, error) {
	if strings.Contains(text, ":") {
		return "", errors.New("it has a colon, and no user of a registry does: a password goes in the file of passwordFile")
	}
	return asWritten(text)
}

// kind is what a credential opens, by the form that it has.
type kind string

const (
	unclear    kind = "unclear" // it has no form, or two
	ofGitHub   kind = "github"
	ofRegistry kind = "registry"
)

// forms are the fields that say what a credential is. It has one of them alone.
var forms = map[string]kind{"githubTokenFile": ofGitHub, "githubApp": ofGitHub, "registry": ofRegistry}

// opener is a credential as the fields that name it see it.
type opener struct {
	kind         kind
	line         int    // of its name
	file         string // with its secret, or its own name when that was refused
	installation int64  // of its App, or 0
}

// given is where each thing goes that has one place alone, and the line that says so.
// The things are those of all credentials and not of each, since two may name the same
// file, as those of an App that is installed twice do.
type given map[string]struct {
	place string
	line  int
}

// elsewhere gives the line by which a thing goes to another place, or 0.
func (g given) elsewhere(thing, place string, line int) int {
	first, is := g[thing]
	if !is {
		first.place, first.line = place, line
		g[thing] = first
	}
	if first.place != place {
		return first.line
	}
	return 0
}

// opening judges the credentials against the fields that name them.
type opening struct {
	*use
	all   map[string]*opener // by their names, which have no capitals
	given given
}

// credentials judges what each one is, who names it, and that what it has goes to one
// place.
func (j judge) credentials() {
	o := opening{j.uses("credentials", len(j.Credentials)), map[string]*opener{}, given{}}
	for i := range j.Credentials {
		o.credential(i)
	}
	for i := range j.Targets {
		o.asking(i)
	}
	o.by(len(j.Profiles) > 0) // with none that was read, nobody knows whose images there are
	for i := range j.Profiles {
		o.pulling(i)
	}
	o.tell("no credential has this name", "nothing uses this credential")
}

// credential reads what one is, and holds each file to what one may have. That others may read one is
// told whatever its mode is now: what makes the file again may give it another one.
func (o opening) credential(i int) {
	entry := item("credentials", i)
	name, named := o.once(entry + ".name")
	one := &opener{kind: o.kindOf(entry), line: name.Place.Line, installation: o.Credentials[i].GitHubApp.InstallationID}
	if named {
		one.file = name.Text()
	}
	for _, field := range []struct{ name, has string }{
		{".githubTokenFile", "a word"}, {".registry.passwordFile", "a word"}, {".githubApp.privateKeyFile", "a key"},
	} {
		file, is := o.once(entry + field.name)
		if !is {
			continue
		}
		one.file = file.Text()
		if line := o.given.elsewhere("the form of "+one.file, field.has, file.Place.Line); line != 0 {
			o.wrong(file, "a file has the private key of an App, or it has a token or a password, and line %d takes this one for the other", line)
		}
	}
	if open, is := o.once(entry + ".unsafeFilePermissions"); is && o.Credentials[i].UnsafeFilePermissions {
		o.Warnings = append(o.Warnings, document.Problem{Place: open.Place, Field: open.Field, What: "the file of this credential is used whoever else may read or change it"})
	}
	if !named {
		return
	}
	if other, twice := o.all[name.Text()]; twice {
		o.wrong(name, "line %d has this name too", other.line)
		return
	}
	o.all[name.Text()] = one
}

// kindOf refuses a credential that has no form, or more than one. One whose value was
// refused is there too, and says what the credential is for.
func (o opening) kindOf(entry string) kind {
	at, read := o.once(entry)
	if !read {
		return unclear
	}
	var written []document.Value
	for _, v := range at.Inside() {
		again := slices.ContainsFunc(written, func(other document.Value) bool { return other.Name() == v.Name() })
		if _, is := forms[v.Name()]; is && !again {
			written = append(written, v)
		}
	}
	if len(written) == 0 {
		if !o.refused[entry] {
			o.wrong(at, "it says no secret: it needs githubTokenFile, githubApp or registry")
		}
		return unclear
	}
	for _, v := range written[1:] {
		o.refuse(v.Key, v.Field, fmt.Sprintf("line %d has another form of this credential, which has one alone", written[0].Key.Line))
	}
	if len(written) > 1 {
		return unclear
	}
	return forms[written[0].Name()]
}

// asking judges the credential by which GitHub is asked for the jobs of an entry.
func (o opening) asking(i int) {
	name, is := o.once(item("targets", i) + ".credential")
	if !is {
		o.by(false)
		return
	}
	o.by(true, name)
	one := o.all[labels.Fold(name.Text())]
	switch {
	case one == nil:
	case one.kind == ofRegistry:
		o.wrong(name, "the credential on line %d is of a registry, and GitHub takes one with githubTokenFile or githubApp", one.line)
	case one.kind == ofGitHub:
		for k, v := range o.taken[item("targets", i)+".urls"] {
			o.sends(one, o.Targets[i].URLs[k].Host, v)
			o.serves(one, o.Targets[i].URLs[k], v)
		}
	}
}

// pulling judges the credential by which the image of a profile is pulled.
func (o opening) pulling(i int) {
	entry := item("profiles", i)
	name, is := o.once(entry + ".imageCredential")
	if !is {
		o.by(!o.refused[entry] && !o.refused[entry+".imageCredential"])
		return
	}
	o.by(true, name)
	image, own := o.once(entry + ".image")
	if !own && !o.refused[entry] && !o.refused[entry+".image"] {
		o.wrong(name, "there is no image beside it, and the one that Runpool chooses needs no credential")
	}
	one := o.all[labels.Fold(name.Text())]
	switch {
	case one == nil:
	case one.kind == ofGitHub:
		o.wrong(name, "the credential on line %d is for GitHub, and an image takes one with registry", one.line)
	case one.kind == ofRegistry && own:
		o.sends(one, registryOf(image.Text()), image)
	}
}

// sends holds a secret to one host. A second one would be given what opens the first.
func (o opening) sends(one *opener, host string, by document.Value) {
	if line := o.given.elsewhere("the secret of "+one.file, host, by.Place.Line); line != 0 {
		o.wrong(by, "line %d sends the secret of its credential to another host, and each file is for one: "+
			"give this host a credential with a file of its own", line)
	}
}

// serves holds an installation of an App to one account, since GitHub makes one for
// each and it opens no other.
func (o opening) serves(one *opener, to address.Address, by document.Value) {
	if one.installation == 0 {
		return
	}
	account := strings.ToLower(to.Owner)
	if to.Scope == address.Enterprise {
		account = "enterprises/" + account
	}
	installation := fmt.Sprintf("installation %d at %s", one.installation, to.Host)
	if line := o.given.elsewhere(installation, account, by.Place.Line); line != 0 {
		o.wrong(by, "line %d has another account with the installation of its credential, and an App has one for each: "+
			"give this account a credential with its own installationID", line)
	}
}
