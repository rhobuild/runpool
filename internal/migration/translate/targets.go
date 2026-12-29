// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package translate

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/labels"
)

// asked is a tier as the jobs of some targets asked for it, which is by one word.
type asked struct {
	tier, word string
	at         document.Value // where the file says the word, or the tier when it says none
	github     bool           // a target whose host GitHub runs has it
	name       string
	labels     []string
}

// targets gives each target what it had, by the same words. A tier becomes a profile for each word that
// it had, and not one with all of them: a set of an organization would then take the jobs of a repository
// that has a target of its own.
func (t *translation) targets(f *config.File) {
	var beside engine.Limits
	if f.Network.UnsafePrivateNetworks {
		beside = capsule.Gateway()
	}
	tiers, credentials := t.tiers(beside), t.credentials()
	var all []*asked
	offered := make([][]*asked, len(t.items("targets")))
	for i, of := range t.items("targets") {
		a := says(t.old, of+".url", address.Address{}, address.Parse)
		if a.URL == "" {
			t.lacks(t.given[of], "it has no url")
		}
		group := says(t.old, of+".runnerGroup", "", name)
		if group == "" && a.Scope != address.Repository {
			group = "Default"
			t.tell(t.given[of], "an organization or an enterprise says its runner group now, and `Default` is the one that GitHub gives when nobody does")
		}
		f.Targets = append(f.Targets, config.Target{
			URLs: []address.Address{a}, RunnerGroup: group, Credential: credentials.of(of, a.Host), CacheVolume: says(t.old, of+".cache.enabled", false, yes),
		})
		for _, set := range t.items(of + ".tiers") {
			tier := says(t.old, set+".tier", "", name)
			if _, is := tiers[tier]; !is {
				t.lacks(t.given[set], "no tier has this id")
			}
			word := says(t.old, set+".scaleSetName", "runpool-"+tier, name)
			if slices.ContainsFunc(offered[i], func(one *asked) bool { return one.word == word }) {
				t.lacks(t.given[set], "another tier of this target has this scaleSetName")
			}
			at := slices.IndexFunc(all, func(one *asked) bool { return one.tier == tier && one.word == word })
			if at < 0 {
				at = len(all)
				all = append(all, &asked{tier: tier, word: word, at: cmp.Or(t.given[set+".scaleSetName"], t.given[set+".tier"])})
			}
			all[at].github = all[at].github || address.GitHubRuns(a.Host)
			offered[i] = append(offered[i], all[at])
		}
	}
	t.name(all)
	for _, one := range all {
		p := tiers[one.tier]
		p.Name, p.Labels = one.name, one.labels
		f.Profiles = append(f.Profiles, p)
	}
	for i, some := range offered {
		for _, one := range some {
			f.Targets[i].Profiles = append(f.Targets[i].Profiles, one.name)
		}
	}
	f.Credentials = credentials.sent
	t.unused("tiers", "targets[].tiers[].tier")
	t.unused("credentials", "targets[].credential")
	t.tell(cmp.Or(t.given["targets"], t.given[""]), "an entry lets in no public repository unless it says so, and each says unsafePublicRepositories: false. "+
		"One that is public needs true there, and no cacheVolume: the pull request of any stranger runs on this machine then")
	t.tell(cmp.Or(t.given["scheduling.parallelism"], t.given["tiers[0].parallelism"], t.given[""]),
		"no number limits how many jobs run at once now, neither of all nor of a tier, which had 1 when it said none: "+
			"as many run as fit beside the reserve, so raise the reserve to have fewer")
}

// name gives each profile the word of its jobs, or a name of its own when no profile may have that one
// alone. The word is a label then, and the workflows stay as they are, or it has no place at all.
func (t *translation) name(all []*asked) {
	tiers, taken := map[string]int{}, map[string]bool{}
	for _, one := range all {
		tiers[one.word]++
		taken[one.word] = true
	}
	for _, one := range all {
		about, why := labels.About(one.word, t.architecture), ""
		switch {
		case about == labels.False:
			why = "it is not true of this machine"
		case one.github && labels.GitHubs(one.word):
			why = "GitHub gives the jobs that ask for it to machines of its own"
		}
		one.name = one.word
		switch {
		case why != "":
			one.name = free("runpool-"+one.tier, taken)
			t.tell(one.at, "no profile may have this word, since %s: the workflows that ask for it have to write %s in runs-on", why, one.name)
		case about == labels.True, one.word == labels.SelfHosted, len(one.word) > labels.MaxProfile, tiers[one.word] > 1:
			one.name, one.labels = free("runpool-"+one.tier, taken), []string{one.word}
		}
	}
}

// free gives a name that nothing has, which is this one or begins as it does, and takes it. It has at
// most the length of the name of a profile.
func free(name string, taken map[string]bool) string {
	for n, end := 2, ""; ; n, end = n+1, fmt.Sprintf("-%d", n) {
		one := strings.TrimRight(name[:min(len(name), labels.MaxProfile-len(end))], "-") + end
		if !taken[one] {
			taken[one] = true
			return one
		}
	}
}

// credentials are those of the file, and the ones that the targets have of them in version 2, which sends
// a secret to one host alone.
type credentials struct {
	*translation
	all   map[string]config.Credential // by their ids
	taken map[string]bool              // the names
	files map[string]bool              // the last part of the path of each
	names map[[2]string]string         // of what is sent, by its id and its host
	sent  []config.Credential
}

// secrets is the folder in the container that the compose file of either version has for them.
const secrets = "/run/secrets/runpool"

func (t *translation) credentials() *credentials {
	c := &credentials{translation: t, all: map[string]config.Credential{}, taken: map[string]bool{}, files: map[string]bool{}, names: map[[2]string]string{}}
	entries, ids := t.items("credentials"), t.ids("credentials")
	for i, of := range entries {
		c.taken[ids[i]] = true
		for _, secret := range []string{".tokenFile", ".privateKeyFile"} {
			if v, is := t.given[of+secret]; is {
				c.files[path.Base(v.Text())] = true
			}
		}
	}
	for i, of := range entries {
		one := config.Credential{Name: ids[i]}
		for strings.Contains(one.Name, "--") { // Version 2 has single hyphens.
			one.Name = strings.ReplaceAll(one.Name, "--", "-")
		}
		if one.Name != ids[i] {
			one.Name = free(one.Name, c.taken)
		}
		mode := t.word(of+".filePermissions", "owner-only", "allow-group-read", "allow-world-read", "ignore-mode-and-owner")
		one.UnsafeFilePermissions = mode != "owner-only"
		if one.UnsafeFilePermissions && mode != "ignore-mode-and-owner" {
			t.tell(t.given[of+".filePermissions"], "unsafeFilePermissions takes its place, and accepts a file of any mode and owner, also one that others may change. "+
				"When the file can belong to root and have the mode 600, give it both and write false")
		}
		if t.word(of+".type", "token", "github_app") == "token" {
			c.without(of, "clientID", "installationID", "privateKeyFile", "privateKeyEnv")
			one.GitHubTokenFile = c.secret(of, "tokenFile", "tokenEnv", "the token", one.Name)
		} else {
			c.without(of, "tokenFile", "tokenEnv")
			one.GitHubApp = config.GitHubApp{
				ClientID:       says(t.old, of+".clientID", "", asWritten),
				InstallationID: says(t.old, of+".installationID", 0, whole),
				PrivateKeyFile: c.secret(of, "privateKeyFile", "privateKeyEnv", "the private key", one.Name),
			}
		}
		c.all[ids[i]] = one
	}
	return c
}

// without refuses the fields of a credential that are of the other type. One that says nothing is not there.
func (c *credentials) without(of string, fields ...string) {
	for _, field := range fields {
		if v, is := c.given[of+"."+field]; is && v.Text() != "" && v.Text() != "0" {
			c.lacks(v, "a credential of this type has none")
		}
	}
}

// secret gives the file of a secret. One that came from a variable gets a file, which a person makes.
func (c *credentials) secret(of, inFile, inVariable, what, name string) string {
	old, variable := says(c.old, of+"."+inFile, "", file), says(c.old, of+"."+inVariable, "", asWritten)
	switch mode, is := c.given[of+".filePermissions"]; {
	case old != "" && variable != "", old == "" && variable == "":
		c.lacks(c.given[of], fmt.Sprintf("1.x asks for one of %s and %s", inFile, inVariable))
		return ""
	case old != "":
		return old
	case is && mode.Text() != "":
		c.lacks(mode, "it is of a file, and this secret comes from a variable")
	}
	made := path.Join(secrets, free(name, c.files))
	c.tell(c.given[of+"."+inVariable], "no secret comes from a variable now: %s", fill(made, what))
	return made
}

// fill says how to make the file of a secret, with the owner and the mode that the controller asks for. What
// a file with that name has already is not lost, nor what is put in it when somebody types this again.
func fill(file, what string) string {
	name := path.Base(file)
	open := (&credential.Unreadable{Path: file, Why: credential.OpenToOthers}).Commands(name)
	typed := slices.Concat([]string{"sudo touch " + name}, open, []string{"sudo vi " + name})
	return fmt.Sprintf("put %s, and nothing else, in the file %s. In the folder of this machine that the container has as %s: %s",
		what, file, path.Dir(file), strings.Join(typed, " && "))
}

// of gives the name of the credential of a target at a host.
func (c *credentials) of(target, host string) string {
	id := says(c.old, target+".credential", "", name)
	one, is := c.all[id]
	if !is {
		c.lacks(c.given[target], "no credential has this id")
		return ""
	}
	if name, is := c.names[[2]string{id, host}]; is {
		return name
	}
	if slices.ContainsFunc(c.sent, func(other config.Credential) bool { return other.Name == one.Name }) {
		one.Name = free(one.Name, c.taken)
		what, file, too := "a token of "+host, &one.GitHubTokenFile, ""
		if *file == "" {
			what, file, too = "the private key of an App of "+host, &one.GitHubApp.PrivateKeyFile, ". Write the clientID and the installationID of that App in the new file"
		}
		*file = path.Join(path.Dir(*file), free(one.Name, c.files))
		c.tell(c.given[target+".credential"], "a secret goes to one host now, and another target sends this one to another, so credentials has %s for this host: %s%s",
			one.Name, fill(*file, what), too)
	}
	c.names[[2]string{id, host}] = one.Name
	c.sent = append(c.sent, one)
	return one.Name
}
