// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package v1_test

import (
	"bytes"
	"cmp"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/egress"
	legacyconfig "github.com/rhobuild/runpool/v2/internal/legacy/config"
	legacyegress "github.com/rhobuild/runpool/v2/internal/legacy/egress"
	"github.com/rhobuild/runpool/v2/internal/migration/translate"
	v1 "github.com/rhobuild/runpool/v2/internal/migration/translate/v1"
)

// silent says what 1.x asks for and nothing else.
const silent = `apiVersion: runpool.rhobuild.com/v1
kind: RunpoolConfig
host: {topology: dedicated-daemon}
targets:
  - {id: app, url: https://github.com/example-company/app, credential: github, tiers: [{tier: standard}]}
credentials:
  - {id: github, tokenFile: /run/secrets/runpool/github}
tiers:
  - {id: standard}
`

// changed is that file with other texts in the place of some of its own, in pairs.
func changed(t *testing.T, pairs ...string) string {
	t.Helper()
	text := silent
	for pair := range slices.Chunk(pairs, 2) {
		if strings.Count(text, pair[0]) != 1 {
			t.Fatalf("%q is not once in the file", pair[0])
		}
		text = strings.Replace(text, pair[0], pair[1], 1)
	}
	return text
}

// machine is the architecture of the tests.
const machine = "amd64"

// both reads a file as each version does: 1.x the file, and version 2 its translation.
func both(t *testing.T, text string) (*legacyconfig.Config, translate.Translation, *config.File) {
	t.Helper()
	dir := t.TempDir()
	before, after := filepath.Join(dir, "config.yaml"), filepath.Join(dir, "config-2.yaml")
	if err := os.WriteFile(before, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	was, err := legacyconfig.LoadFile(before)
	if err != nil {
		t.Fatalf("1.x refuses the file of the test: %v", err)
	}
	of, err := translate.Config("config.yaml", []byte(text), machine)
	if err != nil {
		t.Fatalf("it is not translated:\n%v", err)
	}
	if err := os.WriteFile(after, of.File, 0o600); err != nil {
		t.Fatal(err)
	}
	is, err := config.Load(after, dir, machine, nil)
	if err != nil || of.Refused != nil {
		t.Fatalf("version 2 refuses, and the translation says %v:\n%v\n%s", of.Refused, err, of.File)
	}
	return was, of, is
}

// work is what the jobs of an address get by a word.
type work struct {
	cpu, memory, swap, pids int64
	timeout                 time.Duration
	group, secretFile       string
	open, cache             bool
}

// asRead is a time as version 2 has it, which has no part of a second.
func asRead(d time.Duration) time.Duration { return (d + time.Second - 1).Truncate(time.Second) }

func jobsOf1(c *legacyconfig.Config) map[string]work {
	all := map[string]work{}
	for _, to := range c.Targets {
		by := c.Credentials[slices.IndexFunc(c.Credentials, func(one legacyconfig.Credential) bool { return one.ID == to.CredentialID })]
		for _, set := range to.Tiers {
			has := c.Tiers[slices.IndexFunc(c.Tiers, func(one legacyconfig.Tier) bool { return one.ID == set.TierID })]
			one := work{int64(has.Resources.CPU), int64(has.Resources.Memory), int64(has.Resources.Swap), has.Resources.PIDs, asRead(has.Ceiling()),
				to.RunnerGroup, by.TokenFile + by.PrivateKeyFile, by.FilePermissions != "" && by.FilePermissions != legacyconfig.CredentialFilePermissionsOwnerOnly, to.Cache.Enabled}
			if a, err := address.Parse(to.URL); err == nil && a.Scope != address.Repository {
				one.group = cmp.Or(one.group, "Default")
			}
			all[to.URL+" "+set.ScaleSetName] = one
		}
	}
	return all
}

func jobsOf2(t *testing.T, f *config.File) map[string]work {
	t.Helper()
	all := map[string]work{}
	for _, to := range f.Targets {
		by := f.Credentials[slices.IndexFunc(f.Credentials, func(one config.Credential) bool { return one.Name == to.Credential })]
		for _, name := range to.Profiles {
			has := f.Profiles[slices.IndexFunc(f.Profiles, func(one config.Profile) bool { return one.Name == name })]
			for _, word := range append([]string{name}, has.Labels...) {
				key := to.URLs[0].URL + " " + word
				if _, twice := all[key]; twice {
					t.Errorf("a job that asks for %s may get any of two", key)
				}
				all[key] = work{int64(has.CPU), int64(has.Memory), int64(has.Swap), has.PIDs, has.JobTimeout,
					to.RunnerGroup, by.GitHubTokenFile + by.GitHubApp.PrivateKeyFile, by.UnsafeFilePermissions, to.CacheVolume}
			}
		}
	}
	return all
}

// limits is what the jobs of a file have together.
type limits struct {
	cpu, memory, swap, disk, volumes, volume int64
	unused, history                          time.Duration
	level, format                            string
}

func limitsOf1(c *legacyconfig.Config) limits {
	r, g := c.Host.Reserve, c.Cache.Global
	return limits{int64(r.CPU), int64(r.Memory), int64(r.Swap), int64(max(r.FreeDisk, g.SoftEmergencyFreeBytes)), int64(g.MaxManagedBytes), int64(c.Cache.Defaults.RepositoryMaxBytes),
		asRead(time.Duration(c.Cache.Defaults.UnusedTTL)), c.Retention.Window(), string(c.Observability.Log.Level), string(c.Observability.Log.Format)}
}

func limitsOf2(f *config.File) limits {
	return limits{int64(f.Reserve.CPU), int64(f.Reserve.Memory), int64(f.Reserve.Swap), int64(f.Reserve.FreeDisk), int64(f.CacheVolumes.MaxSize), int64(f.CacheVolumes.MaxSizePerRepository),
		f.CacheVolumes.UnusedFor, f.History.MaxAge, string(f.Log.Level), string(f.Log.Format)}
}

// reached holds that the lists of the two versions leave the same open, for the first address of each /27
// below 10.0.8.0/21 and for those of its first one. The machine is 10.0.9.32 and its Docker has 10.0.9.160/27:
// no range opens those in version 2, which has to be told.
func reached(t *testing.T, was *legacyconfig.Config, of translate.Translation, is *config.File) {
	t.Helper()
	itself := []netip.Prefix{netip.MustParsePrefix("10.0.9.32/32"), netip.MustParsePrefix("10.0.9.160/27")}
	told := slices.ContainsFunc(of.Look, func(one document.Problem) bool { return one.Field == "network.allowPrivateCIDRs" })
	policy := legacyegress.Policy{InternalSubnet: "10.1.0.0/24", UplinkSubnet: "10.2.0.0/24", Deny: []string{itself[0].String(), itself[1].String()}}
	for _, one := range was.Network.AllowPrivateCIDRs {
		policy.Allow = append(policy.Allow, one.String())
	}
	for _, one := range was.Network.DenyCIDRs {
		policy.Deny = append(policy.Deny, one.String())
	}
	of1, err := policy.Compile()
	if err != nil {
		t.Fatal(err)
	}
	// Nothing but the lists closes the other addresses, as in that policy.
	of2, err := egress.Machine{Own: itself[:1], Networks: itself[:1], Engine: itself[1:], Open: true}.Reach(is.Network.DenyCIDRs, is.EveryProfile.AllowPrivateCIDRs)
	if err != nil {
		t.Fatal(err)
	}
	for n := range 2048 {
		a := netip.AddrFrom4([4]byte{10, 0, 8 + byte(n>>8), byte(n)})
		if n >= 32 && n%32 != 0 || of1.Allowed(a) == of2.Allows(a) {
			continue
		}
		if its := itself[0].Contains(a) || itself[1].Contains(a); !its || !told || of2.Allows(a) {
			t.Errorf("%s is open: %t, and it was %t. It is told: %t", a, of2.Allows(a), of1.Allowed(a), told)
		}
	}
}

// same holds that the jobs of a file have in version 2 what they had, each by its word and all together.
func same(t *testing.T, jobs map[string]work, was *legacyconfig.Config, of translate.Translation, is *config.File) {
	t.Helper()
	got := jobsOf2(t, is)
	for by, want := range jobs {
		if got[by] != want {
			t.Errorf("a job that asks for %s gets\n%+v\nand got\n%+v", by, got[by], want)
		}
	}
	if got, want := limitsOf2(is), limitsOf1(was); got != want {
		t.Errorf("all have\n%+v\nand had\n%+v", got, want)
	}
	reached(t, was, of, is)
}

// TestAJobGetsWhatItGot: version 1 itself says what each file meant, with all that it does not say.
func TestAJobGetsWhatItGot(t *testing.T) {
	example, err := os.ReadFile("../../../../deploy/compose/config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const targets, tiers = "  - {id: app, url: https://github.com/example-company/app, credential: github, tiers: [{tier: standard}]}\n", "  - {id: standard}\n"
	sets := func(first, second string) string {
		return "  - {id: app, url: https://github.com/example-company/app, credential: github, tiers: [" + first + "]}\n" +
			"  - {id: site, url: https://github.com/example-company/site, credential: github, tiers: [" + second + "]}\n"
	}
	const two = "  - {id: small, resources: {memory: 1GiB}}\n  - {id: large, resources: {memory: 8GiB}}\n"
	long := strings.Repeat("a", 60)
	for name, text := range map[string]string{
		"the example of 1.3.0": string(example),
		"what nobody said":     silent,
		"keys with nothing":    silent + "cache: {global: , defaults: {unusedTTL: ~}}\nretention: {leaseHistory: null}\nnetwork: {denyCIDRs: }\n",
		"zeros": changed(t, "{topology: dedicated-daemon}", "{topology: dedicated-daemon, reserve: {cpu: 0, memory: 0B, freeDisk: 0B}}",
			"{id: standard}", "{id: standard, resources: {cpu: '0', memory: 0B, pids: 0}}") +
			"cache: {global: {maxManagedBytes: 0B, softEmergencyFreeBytes: 0B}, defaults: {repositoryMaxBytes: 0B, unusedTTL: 0s}}\n",
		"other forms": changed(t, "tiers: [{tier: standard}]", "cache: {enabled: Yes}, tiers: [{tier: standard}]",
			"{id: standard}", "{id: standard, jobTimeout: 30m1.5h, resources: {cpu: 02.50, memory: 010GiB, pids: 0x1_000}}") +
			"cache: {defaults: {unusedTTL: 90500ms}}\n",
		"other numbers": changed(t, targets, sets("{tier: small}", "{tier: large}"), tiers,
			"  - {id: small, resources: {pids: 2000.9}}\n  - {id: large, resources: {pids: 010000}}\n"),
		"a tier with two words":          changed(t, targets, sets("{tier: small}, {tier: large}", "{tier: small, scaleSetName: site}, {tier: large}"), tiers, two),
		"a word of two tiers":            changed(t, targets, sets("{tier: small, scaleSetName: ci}", "{tier: large, scaleSetName: ci}"), tiers, two),
		"words that change their tier":   changed(t, targets, sets("{tier: small, scaleSetName: a}, {tier: large, scaleSetName: b}", "{tier: small, scaleSetName: b}, {tier: large, scaleSetName: a}"), tiers, two),
		"the name that a tier would get": changed(t, targets, sets("{tier: small, scaleSetName: runpool-large}", "{tier: large}"), tiers, two),
		"words of other runners":         changed(t, targets, sets("{tier: small, scaleSetName: self-hosted}", "{tier: large, scaleSetName: linux}"), tiers, two),
		"words that are too long":        changed(t, targets, sets("{tier: "+long+", scaleSetName: b"+long+"}", "{tier: "+long+", scaleSetName: c"+long+"}"), tiers, "  - {id: "+long+"}\n"),
		"a hyphen after another":         changed(t, "credential: github", "credential: my--token", "{id: github,", "{id: my--token, filePermissions: allow-world-read,"),
		"texts of YAML":                  changed(t, "{tier: standard}", "{tier: standard, scaleSetName: 'null'}", "/run/secrets/runpool/github", "\"/run/it's: here #1\""),
		"no runner group":                changed(t, "https://github.com/example-company/app", "https://github.com/enterprises/example"),
		"what is denied and allowed":     silent + "network: {allowPrivateCIDRs: [10.0.8.20/31, 10.0.9.0/24, 10.0.9.0/24], denyCIDRs: [10.0.8.0/22, 10.0.9.64/27, 10.0.8.20/31, 10.0.14.0/24, 10.0.14.0/24]}\n",
		"everything is denied":           silent + "network: {denyCIDRs: [0.0.0.0/0]}\n",
	} {
		t.Run(name, func(t *testing.T) {
			was, of, is := both(t, text)
			same(t, jobsOf1(was), was, of, is)
			if t.Failed() {
				t.Logf("the new file is\n%s", of.File)
			}
		})
	}
}

// paths gives each field of a type of version 1, as the lines of a file have them.
func paths(of reflect.Type, at string) (all []string) {
	switch {
	case of.Kind() == reflect.Slice:
		return paths(of.Elem(), at+"[]")
	case of.Kind() != reflect.Struct || of == reflect.TypeFor[legacyconfig.CIDR]():
		return []string{at}
	}
	for i := range of.NumField() {
		name, _, _ := strings.Cut(of.Field(i).Tag.Get("yaml"), ",")
		all = append(all, paths(of.Field(i).Type, strings.TrimPrefix(at+"."+name, "."))...)
	}
	return all
}

// says gives each field that a value has inside with something written in it, by its path with no number
// of an item.
func says(v document.Value) map[string]bool {
	all := map[string]bool{}
	for _, inside := range v.Inside() {
		if inside.Kind() != document.Nothing {
			all[regexp.MustCompile(`\[[0-9]+\]`).ReplaceAllString(inside.Field, "[]")] = true
			maps.Copy(all, says(inside))
		}
	}
	return all
}

// TestEachFieldIsReadOrNamed, from a file that has all of them: what is named as gone has no place in the
// new file, and all the rest has one or is told. The answer is always the same.
func TestEachFieldIsReadOrNamed(t *testing.T) {
	data, err := os.ReadFile("testdata/everything.yaml")
	if err != nil {
		t.Fatal(err)
	}
	was, of, is := both(t, string(data))
	top, err := document.Read("config.yaml", data, v1.FieldNames())
	if err != nil {
		t.Fatal(err)
	}
	has := says(top)
	look, all := []string{}, paths(reflect.TypeFor[legacyconfig.Config](), "")
	for _, field := range all {
		if !has[field] {
			t.Errorf("the file of the test has no %s", field)
		}
	}
	if len(all) != 52 {
		t.Errorf("1.x has %d fields", len(all))
	}
	gone := map[int]bool{}
	for _, one := range of.Gone {
		for _, line := range one.Lines {
			gone[line] = true
		}
	}
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		key, _, is := strings.Cut(line, ": ")
		if !is || strings.HasPrefix(line, "#") {
			continue
		}
		without := slices.Clone(lines)
		without[i] = key + ":"
		other, err := translate.Config("config.yaml", []byte(strings.Join(without, "\n")), machine)
		same := err == nil && bytes.Equal(other.File, of.File)
		if gone[i+1] && !same {
			t.Errorf("line %d is named as gone, and without it the answer is another one: %s", i+1, line)
		}
		if !gone[i+1] && same && reflect.DeepEqual(other.Look, of.Look) {
			t.Errorf("line %d is passed over: %s", i+1, line)
		}
	}
	for _, one := range of.Look {
		look = append(look, one.Field)
	}
	if want := []string{"scheduling.parallelism", "targets", "credentials[0].filePermissions", "credentials[1].tokenEnv", "credentials[2].privateKeyEnv", "tiers[1].capsuleImage",
		"cache.global.softEmergencyFreeBytes", "network.profile", "network.allowPrivateCIDRs", "network.denyCIDRs[0]"}; !slices.Equal(look, want) {
		t.Errorf("a person has to look at\n%q\nand not at\n%q", want, look)
	}
	jobs := jobsOf1(was)
	for by, one := range jobs {
		// Version 1 had these secrets in variables, and version 2 has a file for each.
		if url, _, _ := strings.Cut(by, " "); one.secretFile == "" {
			one.secretFile = map[string]string{"https://github.com/example-person/app": "/run/secrets/runpool/person", "https://github.example.com/tools/site": "/run/secrets/runpool/server-app"}[url]
			jobs[by] = one
		}
	}
	same(t, jobs, was, of, is)
	if want := (config.GitHubApp{ClientID: "Iv1.0123456789abcdef", InstallationID: 12345678, PrivateKeyFile: "/run/secrets/runpool/company.pem"}); is.Credentials[0].GitHubApp != want {
		t.Errorf("the App is %+v", is.Credentials[0].GitHubApp)
	}
	for range 20 {
		if again, err := translate.Config("config.yaml", data, machine); err != nil || !reflect.DeepEqual(again, of) {
			t.Fatalf("it gives another answer, %v", err)
		}
	}
}
