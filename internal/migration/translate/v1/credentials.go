// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package v1

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/credential"
)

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
