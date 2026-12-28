// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/config/document"
)

// whole has every field, and no two that could be taken for each other say the
// same. What has a default says another thing.
const whole = `apiVersion: runpool.rhobuild.com/v2
isolation: none
reserve: {cpu: 1, memory: 2GiB, swap: 3GiB, freeDisk: 4GiB}
everyProfile:
  labels: [every]
  env: {B: every, A: every}
  files: {/opt/b: every, /opt/a: every}
  allowPrivateCIDRs: [10.0.1.0/24]
profiles:
  - {name: one, labels: [own, other], cpu: 1.5, memory: 5GiB, swap: 6GiB, pids: 700, jobTimeout: 8m, image: example/ci:9, imageCredential: images,
     env: {B: own, C: ""}, files: {/opt/c: own, /opt/b: own}, allowPrivateCIDRs: [10.0.2.0/24]}
  - {name: two, cpu: 1, memory: 1GiB}
targets:
  - {urls: [https://github.com/acme], runnerGroup: Linux builders, credential: app, profiles: [one, two], unsafePublicRepositories: true}
  - {urls: [https://github.com/person/a, https://github.com/person/b], credential: token, profiles: [two], cacheVolume: true}
credentials:
  - {name: app, githubApp: {clientID: client, installationID: 10, privateKeyFile: /run/key}}
  - {name: token, githubTokenFile: /run/token, unsafeFilePermissions: true}
  - {name: images, registry: {username: bot, passwordFile: /run/password}}
cacheVolumes: {maxSize: 12GiB, maxSizePerRepository: 11GiB, unusedFor: 13h}
history: {maxAge: 14h}
log: {level: debug, format: text}
network: {denyCIDRs: [10.0.3.0/24], unsafePrivateNetworks: true}
`

// smallest has the fields that are required, and no other.
const smallest = `apiVersion: runpool.rhobuild.com/v2
isolation: none
reserve: {cpu: 1, memory: 2GiB, freeDisk: 20GiB}
profiles:
  - name: runpool-standard
    cpu: 1.5
    memory: 6GiB
targets:
  - urls: [https://github.com/example-person/website]
    credential: github
    profiles: [runpool-standard]
credentials:
  - name: github
    githubTokenFile: /run/token
`

const (
	gib  = 1 << 30
	core = 1_000_000_000
)

// machine is the architecture of most tests, as Go says it.
const machine = "amd64"

func parsed(t *testing.T, file string) *File {
	t.Helper()
	f, err := Parse("config.yaml", []byte(file), machine)
	if err != nil {
		t.Fatalf("it is refused:\n%v", err)
	}
	return f
}

func ranges(texts ...string) (all []netip.Prefix) {
	for _, text := range texts {
		all = append(all, netip.MustParsePrefix(text))
	}
	return all
}

func addresses(t *testing.T, texts ...string) (all []address.Address) {
	t.Helper()
	for _, text := range texts {
		one, err := address.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, one)
	}
	return all
}

// same tells each part of two files that differs.
func same(t *testing.T, got, want *File) {
	t.Helper()
	g, w := reflect.ValueOf(*got), reflect.ValueOf(*want)
	for i := range g.NumField() {
		if one, other := g.Field(i).Interface(), w.Field(i).Interface(); !reflect.DeepEqual(one, other) {
			t.Errorf("%s is\n%+v\nand has to be\n%+v", g.Type().Field(i).Name, one, other)
		}
	}
}

// TestEachFieldGoesToItsPlace, and what stands in everyProfile is in each profile
// too: labels and ranges add up, and its own variable or file wins.
func TestEachFieldGoesToItsPlace(t *testing.T) {
	const ofEvery, ofOne = "everyProfile.files.?", "profiles[0].files.?"
	at := func(line, column int, field string) Where {
		return Where{document.Place{File: "config.yaml", Line: line, Column: column}, field}
	}
	everyB, everyA := Placed{"/opt/b", "every", at(7, 19, ofEvery)}, Placed{"/opt/a", "every", at(7, 34, ofEvery)}
	ownC, ownB := Placed{"/opt/c", "own", at(11, 44, ofOne)}, Placed{"/opt/b", "own", at(11, 57, ofOne)}
	every := Shared{
		Labels:            []string{"every"},
		Env:               []Variable{{"B", "every"}, {"A", "every"}},
		Files:             []Placed{everyB, everyA},
		AllowPrivateCIDRs: ranges("10.0.1.0/24"),
	}
	same(t, parsed(t, whole), &File{
		Isolation:    None,
		Reserve:      Reserve{CPU: 1 * core, Memory: 2 * gib, Swap: 3 * gib, FreeDisk: 4 * gib},
		EveryProfile: every,
		Profiles: []Profile{{
			Name: "one", Where: at(10, 5, "profiles[0]"),
			Shared: Shared{
				Labels:            []string{"every", "own", "other"},
				Env:               []Variable{{"A", "every"}, {"B", "own"}, {"C", ""}},
				Files:             []Placed{everyA, ownB, ownC},
				AllowPrivateCIDRs: ranges("10.0.1.0/24", "10.0.2.0/24"),
			},
			CPU: 1.5 * core, Memory: 5 * gib, Swap: 6 * gib, PIDs: 700, JobTimeout: 8 * time.Minute,
			Image: "example/ci:9", ImageCredential: "images",
		}, {
			Name: "two", Where: at(12, 5, "profiles[1]"),
			Shared: Shared{
				Labels:            []string{"every"},
				Env:               []Variable{{"A", "every"}, {"B", "every"}},
				Files:             []Placed{everyA, everyB},
				AllowPrivateCIDRs: ranges("10.0.1.0/24"),
			},
			CPU: 1 * core, Memory: 1 * gib, PIDs: 1024, JobTimeout: 8 * time.Hour,
		}},
		Targets: []Target{{
			URLs: addresses(t, "https://github.com/acme"), RunnerGroup: "Linux builders", Credential: "app", Profiles: []string{"one", "two"},
			UnsafePublicRepositories: true,
		}, {
			URLs:       addresses(t, "https://github.com/person/a", "https://github.com/person/b"),
			Credential: "token", Profiles: []string{"two"}, CacheVolume: true,
		}},
		Credentials: []Credential{
			{Name: "app", GitHubApp: GitHubApp{ClientID: "client", InstallationID: 10, PrivateKeyFile: "/run/key"}},
			{Name: "token", GitHubTokenFile: "/run/token", UnsafeFilePermissions: true},
			{Name: "images", Registry: Registry{Username: "bot", PasswordFile: "/run/password"}},
		},
		CacheVolumes: CacheVolumes{MaxSize: 12 * gib, MaxSizePerRepository: 11 * gib, UnusedFor: 13 * time.Hour},
		History:      History{MaxAge: 14 * time.Hour},
		Log:          Log{Level: LevelDebug, Format: FormatText},
		Network:      Network{DenyCIDRs: ranges("10.0.3.0/24"), UnsafePrivateNetworks: true},
		Warnings: document.Problems{at(18, 71, "credentials[1].unsafeFilePermissions").
			wrong("the file of this credential is used whoever else may read or change it")},
	})
}

func TestAnAbsentFieldHasItsDefault(t *testing.T) {
	same(t, parsed(t, smallest), &File{
		Isolation: None,
		Reserve:   Reserve{CPU: 1 * core, Memory: 2 * gib, FreeDisk: 20 * gib},
		Profiles: []Profile{{
			Name: "runpool-standard", Where: Where{document.Place{File: "config.yaml", Line: 5, Column: 5}, "profiles[0]"},
			CPU: 1.5 * core, Memory: 6 * gib, PIDs: 1024, JobTimeout: 8 * time.Hour,
		}},
		Targets: []Target{{
			URLs: addresses(t, "https://github.com/example-person/website"), Credential: "github", Profiles: []string{"runpool-standard"},
		}},
		Credentials:  []Credential{{Name: "github", GitHubTokenFile: "/run/token"}},
		CacheVolumes: CacheVolumes{MaxSize: 150 * gib, MaxSizePerRepository: 15 * gib, UnusedFor: 720 * time.Hour},
		History:      History{MaxAge: 2160 * time.Hour},
		Log:          Log{Level: LevelInfo, Format: FormatJSON},
	})
}

// TestAProfileAddsToItsOwnAlone, though those that say nothing have one list.
func TestAProfileAddsToItsOwnAlone(t *testing.T) {
	f := parsed(t, two+"everyProfile: {env: {A: a, B: b, C: c}}\n")
	small, large := append(f.Profiles[0].Env, Variable{"D", "small"}), append(f.Profiles[1].Env, Variable{"D", "large"})
	if small[3].Value != "small" || large[3].Value != "large" {
		t.Errorf("one has %v, and the other %v", small, large)
	}
}
