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
		slugged  = "it has to be small letters from a to z and digits, with single hyphens between them, at most 64 in all"
		whole    = "it has to be the whole path of a file, which begins with / and has no // and no . or .. in it"
		unknown  = "no credential has this name"
		twoForms = "line 11 has another form of this credential, which has one alone"
		twoUses  = "a file has the private key of an App, or it has a token or a password, and line 11 takes this one for the other"
		noSecret = "it says no secret: it needs githubTokenFile, githubApp or registry"
		colon    = "it has a colon, and no user of a registry does: a password goes in the file of passwordFile"
		spaced   = "it begins or ends with a space"
		noImage  = "there is no image beside it, and the one that Runpool chooses needs no credential"
	)
	elsewhere := func(line string) string {
		return "line " + line + " sends the secret of its credential to another host, and each file is for one: give this host a credential with a file of its own"
	}
	otherAccount := func(line string) string {
		return "line " + line + " has another account with the installation of its credential, and an App has one for each: " +
			"give this account a credential with its own installationID"
	}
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
	)
	refusals(t, map[string]judged{
		"a name with a capital": {
			changed(t, "name: person", "name: »Person", "credential: person", "credential: Person"), "credentials[0].name: " + slugged,
		},
		"a name with two hyphens": {images("name: images", "name: »ima--ges"), "credentials[2].name: " + slugged},
		"a name that is too long": {
			images("name: images", "name: »"+strings.Repeat("a", 65), "Credential: images", "Credential: "+strings.Repeat("a", 65)), "credentials[2].name: " + slugged,
		},
		"a name twice": {
			changed(t, "name: company", "name: »person", "credential: company", "credential: person"), "credentials[1].name: line 11 has this name too",
		},
		"a name twice, of which the first is asked for": {
			images("name: images", "name: »person", "imageCredential: images", "imageCredential: »person"),
			"profiles[0].imageCredential: the credential on line 11 is for GitHub, and an image takes one with registry\n" +
				"credentials[2].name: line 11 has this name too",
		},
		"a name that no credential has": {
			changed(t, "credential: company", "credential: »compani", "name: company", "name: »company"),
			"targets[1].credential: " + unknown + "\ncredentials[1].name: nothing uses this credential",
		},
		"a name with other capitals": {
			changed(t, "credential: company", "credential: »Company"), "targets[1].credential: line 12 has this name with other capitals: write it as it is there",
		},
		"a name of an image that no credential has": {
			images("imageCredential: images", "imageCredential: »image", "name: images", "name: »images"),
			"profiles[0].imageCredential: " + unknown + "\ncredentials[2].name: nothing uses this credential",
		},
		"a credential that nothing uses": {
			changed(t, "credential: company", "credential: person", "name: company", "name: »company"), "credentials[1].name: nothing uses this credential",
		},
		"a token and an App": {changed(t, person, person+", »"+app), "credentials[0].githubApp: " + twoForms},
		"an App and a token": {changed(t, person, app+", »"+person), "credentials[0].githubTokenFile: " + twoForms},
		"a token and a registry": {
			changed(t, person, person+", »registry: {username: bot, passwordFile: /run/images}"), "credentials[0].registry: " + twoForms,
		},
		"a token and a registry, for an image": {
			images("registry: {username: bot", "githubTokenFile: /run/images, »registry: {username: bot"),
			"credentials[2].registry: line 13 has another form of this credential, which has one alone",
		},
		"a token that is refused and a registry": {
			changed(t, person, "githubTokenFile: »person, »registry: {username: bot, passwordFile: /run/images}"),
			"credentials[0].githubTokenFile: " + whole + "\ncredentials[0].registry: " + twoForms,
		},
		"a token twice": {
			changed(t, person, person+", »"+company), "credentials[0].githubTokenFile: it is here again, and the first is on line 11",
		},
		"a registry that is refused, for GitHub": {
			changed(t, "credential: person", "credential: »person", person, "registry: »/run/person"),
			"targets[0].credential: the credential on line 11 is of a registry, and GitHub takes one with githubTokenFile or githubApp\n" +
				"credentials[0].registry: " + aMapping,
		},
		"no form at all": {changed(t, "{name: person, "+person+"}", "»{name: person}"), "credentials[0]: " + noSecret},
		"a registry for GitHub": {
			images("credential: person", "credential: »images", "name: person", "name: »person"),
			"targets[0].credential: the credential on line 13 is of a registry, and GitHub takes one with githubTokenFile or githubApp\n" +
				"credentials[0].name: nothing uses this credential",
		},
		"a registry for GitHub, with other capitals": {
			images("credential: person", "credential: »»Images", "name: person", "name: »person"),
			"targets[0].credential: the credential on line 13 is of a registry, and GitHub takes one with githubTokenFile or githubApp\n" +
				"targets[0].credential: line 13 has this name with other capitals: write it as it is there\n" +
				"credentials[0].name: nothing uses this credential",
		},
		"a registry for GitHub, with a field that there is not": {
			changed(t, "credential: person", "credential: »person", person, "registry: »{»user: bot, passwordFile: /run/person}"),
			"targets[0].credential: the credential on line 11 is of a registry, and GitHub takes one with githubTokenFile or githubApp\n" +
				"credentials[0].registry.username: " + required + "\n" +
				"credentials[0].registry.?: there is no such field here, and there are username, passwordFile",
		},
		"a token for an image": {
			images("imageCredential: images", "imageCredential: »person", "name: images", "name: »images"),
			"profiles[0].imageCredential: the credential on line 11 is for GitHub, and an image takes one with registry\n" +
				"credentials[2].name: nothing uses this credential",
		},
		"an image credential with no image": {images("image: ghcr.io/example-company/ci:1, imageCredential: images", "imageCredential: »images"), "profiles[0].imageCredential: " + noImage},
		"a credential for two servers": {
			changed(t, "https://github.com/example-company", "»https://github.example.com/example-company", "credential: company", "credential: person", "  - {name: company, githubTokenFile: /run/company}\n", ""),
			"targets[1].urls[0]: " + elsewhere("8"),
		},
		"a credential for two servers of one entry": {
			changed(t, ofPerson, ofPerson+", »https://github.example.com/example-person/app, https://github.com/example-person/site"),
			"targets[0].urls[1]: " + elsewhere("8"),
		},
		"a credential for two registries": {
			images("memory: 4GiB}", "memory: 4GiB, image: »example-company/ci:1, imageCredential: images}"), "profiles[1].image: " + elsewhere("5"),
		},
		"a file for two servers": {
			changed(t, "https://github.com/example-company", "»https://github.example.com/example-company", "/run/company", "/run/person"),
			"targets[1].urls[0]: " + elsewhere("8"),
		},
		"a key for two servers": {
			changed(t, "https://github.com/example-company", "»https://github.example.com/example-company", person, app, "githubTokenFile: /run/company", app),
			"targets[1].urls[0]: " + elsewhere("8"),
		},
		"a file for GitHub and a registry": {
			images("image: ghcr.io", "image: »ghcr.io", "/run/images", "/run/person"), "profiles[0].image: " + elsewhere("8"),
		},
		"an App for two accounts of one entry": {
			changed(t, ofPerson, ofPerson+", »https://github.com/another-person/app, https://github.com/Example-Person/site", person, app),
			"targets[0].urls[1]: " + otherAccount("8"),
		},
		"an App for two accounts, by two credentials": {
			changed(t, ofCompany, "»"+ofCompany, person, app, company, strings.Replace(app, "/run/key", "/run/another", 1)),
			"targets[1].urls[0]: " + otherAccount("8"),
		},
		"an App for an organization and an enterprise of its name": {
			changed(t, ofCompany, ofCompany+", »https://github.com/enterprises/example-company", company, app), "targets[1].urls[1]: " + otherAccount("9"),
		},
		"a file that is a token and a key": {
			changed(t, company, "githubApp: {clientID: client, installationID: 1, privateKeyFile: »/run/person}"),
			"credentials[1].githubApp.privateKeyFile: " + twoUses,
		},
		"a file that is a token and a key, of a name that is refused": {
			images("name: images, registry: {username: bot, passwordFile: /run/images}", "name: »Images, githubApp: {clientID: client, installationID: 1, privateKeyFile: »/run/person}"),
			"credentials[2].name: " + slugged + "\ncredentials[2].githubApp.privateKeyFile: " + twoUses,
		},
		"a token in the place of its file": {changed(t, "/run/person", "»person"), "credentials[0].githubTokenFile: " + whole},
		"a file with a way back":           {images("/run/images", "»/run/../images"), "credentials[2].registry.passwordFile: " + whole},
		"a key that is a folder":           {changed(t, person, "githubApp: {clientID: client, installationID: 1, privateKeyFile: »/run/}"), "credentials[0].githubApp.privateKeyFile: " + whole},
		"a password beside its user":       {images("username: bot", "username: »'bot:word'"), "credentials[2].registry.username: " + colon},
		"a space that nobody sees":         {images("username: bot", "username: »'bot '"), "credentials[2].registry.username: " + spaced},
		"a space after the ID of an App":   {changed(t, person, strings.Replace(app, "client,", "»'client ',", 1)), "credentials[0].githubApp.clientID: " + spaced},
	})
	for name, file := range map[string]string{
		"a registry":                images(),
		"two images of a registry":  images("memory: 4GiB}", "memory: 4GiB, image: GHCR.io/example-company/other:1, imageCredential: images}"),
		"two images of Docker Hub":  images("ghcr.io/example-company/ci:1", "docker.io/example/ci:1", "memory: 4GiB}", "memory: 4GiB, image: example/ci:2, imageCredential: images}"),
		"an App installed twice":    changed(t, person, app, company, strings.Replace(app, "ID: 1", "ID: 2", 1)),
		"one number of two servers": changed(t, person, app, company, strings.Replace(app, "/run/key", "/run/another", 1), ofCompany, "https://github.example.com/example-company"),
		"the longest name":          strings.ReplaceAll(images(), "images", "9"+strings.Repeat("a", 63)),
		"a token of two addresses":  changed(t, "credential: company", "credential: person", "  - {name: company, githubTokenFile: /run/company}\n", ""),
	} {
		t.Run(name, func(t *testing.T) { accepted(t, judged{file: file}) })
	}
}
