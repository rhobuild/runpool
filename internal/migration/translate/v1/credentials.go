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
	*translator
	byID       map[string]config.Credential
	usedNames  map[string]bool
	usedFiles  map[string]bool      // the last part of the path of each
	nameByHost map[[2]string]string // the name in the new file, by the id in the old one and the host
	output     []config.Credential  // those of the new file
}

// secretsDir is the folder in the container that the compose file of either version has for them.
const secretsDir = "/run/secrets/runpool"

func (t *translator) credentials() *credentials {
	c := &credentials{translator: t, byID: map[string]config.Credential{}, usedNames: map[string]bool{}, usedFiles: map[string]bool{}, nameByHost: map[[2]string]string{}}
	items, ids := t.itemPaths("credentials"), t.uniqueIDs("credentials")
	for i, item := range items {
		c.usedNames[ids[i]] = true
		for _, field := range []string{".tokenFile", ".privateKeyFile"} {
			if v, is := t.values[item+field]; is {
				c.usedFiles[path.Base(v.Text())] = true
			}
		}
	}
	for i, item := range items {
		translated := config.Credential{Name: ids[i]}
		for strings.Contains(translated.Name, "--") { // Version 2 has single hyphens.
			translated.Name = strings.ReplaceAll(translated.Name, "--", "-")
		}
		if translated.Name != ids[i] {
			translated.Name = uniqueName(translated.Name, c.usedNames)
		}
		permissions := t.enumValue(item+".filePermissions", "owner-only", "allow-group-read", "allow-world-read", "ignore-mode-and-owner")
		translated.UnsafeFilePermissions = permissions != "owner-only"
		if translated.UnsafeFilePermissions && permissions != "ignore-mode-and-owner" {
			t.addNotice(t.values[item+".filePermissions"], "unsafeFilePermissions takes its place, and accepts a file of any mode and owner, also one that others may change. "+
				"When the file can belong to root and have the mode 600, give it both and write false")
		}
		if t.enumValue(item+".type", "token", "github_app") == "token" {
			c.rejectFields(item, "clientID", "installationID", "privateKeyFile", "privateKeyEnv")
			translated.GitHubTokenFile = c.secretFile(item, "tokenFile", "tokenEnv", "the token", translated.Name)
		} else {
			c.rejectFields(item, "tokenFile", "tokenEnv")
			translated.GitHubApp = config.GitHubApp{
				ClientID:       valueOr(t.source, item+".clientID", "", parseText),
				InstallationID: valueOr(t.source, item+".installationID", 0, parseInteger),
				PrivateKeyFile: c.secretFile(item, "privateKeyFile", "privateKeyEnv", "the private key", translated.Name),
			}
		}
		c.byID[ids[i]] = translated
	}
	return c
}

// rejectFields refuses the fields of a credential that are of the other type. One that says nothing is not
// there.
func (c *credentials) rejectFields(item string, fields ...string) {
	for _, field := range fields {
		if v, is := c.values[item+"."+field]; is && v.Text() != "" && v.Text() != "0" {
			c.addInconsistent(v, "a credential of this type has none")
		}
	}
}

// secretFile gives the file of a secret. One that came from a variable gets a file with this name, which a
// person makes. Kind says in the notice which secret it is.
func (c *credentials) secretFile(item, fileField, envField, kind, name string) string {
	file, variable := valueOr(c.source, item+"."+fileField, "", parsePath), valueOr(c.source, item+"."+envField, "", parseText)
	switch permissions, is := c.values[item+".filePermissions"]; {
	case file != "" && variable != "", file == "" && variable == "":
		c.addInconsistent(c.values[item], fmt.Sprintf("1.x asks for one of %s and %s", fileField, envField))
		return ""
	case file != "":
		return file
	case is && permissions.Text() != "":
		c.addInconsistent(permissions, "it is of a file, and this secret comes from a variable")
	}
	file = path.Join(secretsDir, uniqueName(name, c.usedFiles))
	c.addNotice(c.values[item+"."+envField], "no secret comes from a variable now: %s", secretFileCommands(file, kind))
	return file
}

// secretFileCommands says how to make the file of a secret, with the owner and the mode that the controller
// asks for. What a file with that name has already is not lost, nor what is put in it when somebody types
// this again.
func secretFileCommands(file, kind string) string {
	name := path.Base(file)
	restrict := (&credential.Unreadable{Path: file, Why: credential.OpenToOthers}).Commands(name)
	commands := slices.Concat([]string{"sudo touch " + name}, restrict, []string{"sudo vi " + name})
	return fmt.Sprintf("put %s, and nothing else, in the file %s. In the folder of this machine that the container has as %s: %s",
		kind, file, path.Dir(file), strings.Join(commands, " && "))
}

// nameFor gives the name that the credential of a target has in the new file, for the host of that target.
func (c *credentials) nameFor(target, host string) string {
	id := valueOr(c.source, target+".credential", "", parseName)
	translated, is := c.byID[id]
	if !is {
		c.addInconsistent(c.values[target], "no credential has this id")
		return ""
	}
	if name, is := c.nameByHost[[2]string{id, host}]; is {
		return name
	}
	if slices.ContainsFunc(c.output, func(other config.Credential) bool { return other.Name == translated.Name }) {
		translated.Name = uniqueName(translated.Name, c.usedNames)
		kind, file, alsoWrite := "a token of "+host, &translated.GitHubTokenFile, ""
		if *file == "" {
			kind, file = "the private key of an App of "+host, &translated.GitHubApp.PrivateKeyFile
			alsoWrite = ". Write the clientID and the installationID of that App in the new file"
		}
		*file = path.Join(path.Dir(*file), uniqueName(translated.Name, c.usedFiles))
		c.addNotice(c.values[target+".credential"], "a secret goes to one host now, and another target sends this one to another, so credentials has %s for this host: %s%s",
			translated.Name, secretFileCommands(*file, kind), alsoWrite)
	}
	c.nameByHost[[2]string{id, host}] = translated.Name
	c.output = append(c.output, translated)
	return translated.Name
}
