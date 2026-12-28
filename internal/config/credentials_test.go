// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"strings"
	"testing"
)

// TestACredentialOpensOnePlace: its form, who names it, and where its secret goes.
func TestACredentialOpensOnePlace(t *testing.T) {
	const (
		slugged   = "it has to be small letters from a to z and digits, with single hyphens between them, at most 64 in all"
		whole     = "it has to be the whole path of a file, which begins with / and has no // and no . or .. in it"
		unused    = "nothing uses this credential"
		elsewhere = " sends the secret of its credential to another host, and each file is for one: give this host a credential with a file of its own"
		account   = "line 8 has another account with the installation of its credential, and an App has one for each: " +
			"give this account a credential with its own installationID"
	)
	// images is that file with a registry, whose credential is of the first profile.
	images := func(pairs ...string) string {
		file := changed(t, "memory: 2GiB}", "memory: 2GiB, image: ghcr.io/example-company/ci:1, imageCredential: images}") +
			"  - {name: images, registry: {username: bot, passwordFile: /run/images}}\n"
		return edited(t, file, pairs...)
	}
	const (
		person, company = "githubTokenFile: /run/person", "githubTokenFile: /run/company"
		app             = "githubApp: {clientID: client, installationID: 1, privateKeyFile: /run/key}"
		ofPerson        = "https://github.com/example-person/app"
		ofCompany       = "https://github.com/example-company"
		ofServer        = "https://github.example.com/example-company"
	)
	refusals(t, map[string]judged{
		"a name with a capital": {
			changed(t, "name: person", "name: »Person", "credential: person", "credential: Person"), "credentials[0].name: " + slugged,
		},
		"a name that is too long": {images("name: images", "name: »"+strings.Repeat("a", 65)), "credentials[2].name: " + slugged},
		"a name twice": {
			changed(t, "name: company", "name: »person", "credential: company", "credential: person"), "credentials[1].name: line 11 has this name too",
		},
		"a name that no credential has": {
			changed(t, "credential: company", "credential: »compani", "name: company", "name: »company"),
			"targets[1].credential: no credential has this name\ncredentials[1].name: " + unused,
		},
		"a name with other capitals": {
			changed(t, "credential: company", "credential: »Company"), "targets[1].credential: line 12 has this name with other capitals: write it as it is there",
		},
		"two forms": {
			changed(t, person, person+", »"+app), "credentials[0].githubApp: line 11 has another form of this credential, which has one alone",
		},
		"no form": {
			changed(t, "{name: person, "+person+"}", "»{name: person}"), "credentials[0]: it says no secret: it needs githubTokenFile, githubApp or registry",
		},
		"a registry for GitHub": {
			images("credential: person", "credential: »images", "name: person", "name: »person"),
			"targets[0].credential: the credential on line 13 is of a registry, and GitHub takes one with githubTokenFile or githubApp\n" +
				"credentials[0].name: " + unused,
		},
		"a token for an image": {
			images("imageCredential: images", "imageCredential: »person", "name: images", "name: »images"),
			"profiles[0].imageCredential: the credential on line 11 is for GitHub, and an image takes one with registry\n" +
				"credentials[2].name: " + unused,
		},
		"a credential with no image": {
			images("image: ghcr.io/example-company/ci:1, imageCredential: images", "imageCredential: »images"),
			"profiles[0].imageCredential: there is no image beside it, and the one that Runpool chooses needs no credential",
		},
		"a credential for two registries": {
			images("memory: 4GiB}", "memory: 4GiB, image: »example-company/ci:1, imageCredential: images}"), "profiles[1].image: line 5" + elsewhere,
		},
		"a file for two servers": {
			changed(t, ofCompany, "»"+ofServer, "/run/company", "/run/person"), "targets[1].urls[0]: line 8" + elsewhere,
		},
		"an App for two accounts": {
			changed(t, ofPerson, ofPerson+", »https://github.com/another-person/app, https://github.com/Example-Person/site", person, app),
			"targets[0].urls[1]: " + account,
		},
		"an App for two accounts, by two credentials": {
			changed(t, ofCompany, "»"+ofCompany, person, app, company, strings.Replace(app, "/run/key", "/run/another", 1)), "targets[1].urls[0]: " + account,
		},
		"an App for an organization and an enterprise of its name": {
			changed(t, ofCompany, ofCompany+", »https://github.com/enterprises/example-company", company, app),
			"targets[1].urls[1]: " + strings.Replace(account, "8", "9", 1),
		},
		"a file that is a token and a key": {
			changed(t, company, "githubApp: {clientID: client, installationID: 1, privateKeyFile: »/run/person}"),
			"credentials[1].githubApp.privateKeyFile: a file has the private key of an App, or it has a token or a password, and line 11 takes this one for the other",
		},
		"an installation that is none":     {changed(t, person, strings.Replace(app, "ID: 1", "ID: »0", 1)), "credentials[0].githubApp.installationID: " + overZero},
		"a token in the place of its file": {changed(t, "/run/person", "»person"), "credentials[0].githubTokenFile: " + whole},
		"a password beside its user": {
			images("username: bot", "username: »'bot:word'"),
			"credentials[2].registry.username: it has a colon, and no user of a registry does: a password goes in the file of passwordFile",
		},
	})
	for name, file := range map[string]string{
		"two images of a registry":  images("memory: 4GiB}", "memory: 4GiB, image: GHCR.io/example-company/other:1, imageCredential: images}"),
		"two images of Docker Hub":  images("ghcr.io/example-company/ci:1", "docker.io/example/ci:1", "memory: 4GiB}", "memory: 4GiB, image: example/ci:2, imageCredential: images}"),
		"an App installed twice":    changed(t, person, app, company, strings.Replace(app, "ID: 1", "ID: 2", 1)),
		"one number of two servers": changed(t, person, app, company, strings.Replace(app, "/run/key", "/run/another", 1), ofCompany, ofServer),
		"a token of two addresses":  changed(t, "credential: company", "credential: person", "  - {name: company, githubTokenFile: /run/company}\n", ""),
	} {
		t.Run(name, func(t *testing.T) { accepted(t, judged{file: file}) })
	}
}
