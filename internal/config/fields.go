// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"errors"
	"net/netip"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/config/scalar"
	"github.com/rhobuild/runpool/v2/internal/egress"
)

// field is one field of a mapping. The table of them is the one place that says
// which there are, which have to be there, what the others say when they are not,
// and what one text may be by itself. One of the last five says what is written in
// it, and takes it.
type field struct {
	name     string
	required bool   // when its mapping is there
	preset   string // its default, as a file would say it
	empty    bool   // a text in it may be ""

	key func(string) error // what a key may be, of those that the operator chooses

	text  func(string) error            // one text
	texts func(string) error            // a list of them, which it takes one by one
	pairs func(name, text string) error // a mapping whose keys the operator chooses
	block []field                       // a mapping
	items func() []field                // a list of mappings: each call adds one, and gives its fields
}

func (f *File) fields() []field {
	return []field{
		{name: "apiVersion", required: true, text: thisVersion},
		{name: "isolation", required: true, text: oneOf(&f.Isolation, None)},
		{name: "reserve", required: true, block: []field{
			{name: "cpu", required: true, text: put(&f.Reserve.CPU, scalar.ParseProcessors)},
			{name: "memory", required: true, text: put(&f.Reserve.Memory, scalar.ParseSize)},
			{name: "swap", preset: "0B", text: put(&f.Reserve.Swap, scalar.ParseSize)},
			{name: "freeDisk", required: true, text: put(&f.Reserve.FreeDisk, scalar.ParseSize)},
		}},
		{name: "everyProfile", block: f.EveryProfile.fields()},
		{name: "profiles", required: true, items: more(&f.Profiles, (*Profile).fields)},
		{name: "targets", required: true, items: more(&f.Targets, (*Target).fields)},
		{name: "credentials", required: true, items: more(&f.Credentials, (*Credential).fields)},
		{name: "cacheVolumes", block: []field{
			{name: "maxSize", preset: "150GiB", text: put(&f.CacheVolumes.MaxSize, scalar.Positive(scalar.ParseSize))},
			{name: "maxSizePerRepository", preset: "15GiB", text: put(&f.CacheVolumes.MaxSizePerRepository, scalar.Positive(scalar.ParseSize))},
			{name: "unusedFor", preset: "720h", text: put(&f.CacheVolumes.UnusedFor, scalar.ParseDuration)},
		}},
		{name: "history", block: []field{
			{name: "maxAge", preset: "2160h", text: put(&f.History.MaxAge, scalar.ParseDuration)},
		}},
		{name: "log", block: []field{
			{name: "level", preset: "info", text: oneOf(&f.Log.Level, LevelDebug, LevelInfo, LevelWarn, LevelError)},
			{name: "format", preset: "json", text: oneOf(&f.Log.Format, FormatJSON, FormatText)},
		}},
		{name: "network", block: []field{
			{name: "denyCIDRs", texts: add(&f.Network.DenyCIDRs, ipv4Range)},
			{name: "unsafePrivateNetworks", preset: "false", text: put(&f.Network.UnsafePrivateNetworks, scalar.ParseBool)},
		}},
	}
}

func (s *Shared) fields() []field {
	return []field{
		{name: "labels", texts: add(&s.Labels, oneWord)},
		{name: "env", empty: true, key: variableName, pairs: addNamed(&s.Env, oneVariable)},
		{name: "files", key: placeInJob, pairs: addNamed(&s.Files, onePlaced)},
		{name: "allowPrivateCIDRs", texts: add(&s.AllowPrivateCIDRs, ipv4Range)},
	}
}

func (p *Profile) fields() []field {
	return append([]field{
		{name: "name", required: true, text: put(&p.Name, profileName)},
		{name: "cpu", required: true, text: put(&p.CPU, processorsOfJob)},
		{name: "memory", required: true, text: put(&p.Memory, memoryOfJob)},
		{name: "swap", preset: "0B", text: put(&p.Swap, scalar.ParseSize)},
		{name: "pids", preset: "1024", text: put(&p.PIDs, processesOfJob)},
		{name: "jobTimeout", preset: "8h", text: put(&p.JobTimeout, timeOfJob)},
		{name: "image", text: put(&p.Image, oneImage)},
		{name: "imageCredential", text: put(&p.ImageCredential, asWritten)},
	}, p.Shared.fields()...)
}

func (t *Target) fields() []field {
	return []field{
		{name: "urls", required: true, texts: add(&t.URLs, address.Parse)},
		{name: "runnerGroup", text: put(&t.RunnerGroup, asWritten)},
		{name: "credential", required: true, text: put(&t.Credential, asWritten)},
		{name: "profiles", required: true, texts: add(&t.Profiles, asWritten)},
		{name: "cacheVolume", preset: "false", text: put(&t.CacheVolume, scalar.ParseBool)},
		{name: "unsafePublicRepositories", preset: "false", text: put(&t.UnsafePublicRepositories, scalar.ParseBool)},
	}
}

func (c *Credential) fields() []field {
	return []field{
		{name: "name", required: true, text: put(&c.Name, slug)},
		{name: "githubTokenFile", text: put(&c.GitHubTokenFile, wholePath)},
		{name: "githubApp", block: []field{
			{name: "clientID", required: true, text: put(&c.GitHubApp.ClientID, asWritten)},
			{name: "installationID", required: true, text: put(&c.GitHubApp.InstallationID, scalar.Positive(scalar.ParseWhole))},
			{name: "privateKeyFile", required: true, text: put(&c.GitHubApp.PrivateKeyFile, wholePath)},
		}},
		{name: "registry", block: []field{
			{name: "username", required: true, text: put(&c.Registry.Username, accountName)},
			{name: "passwordFile", required: true, text: put(&c.Registry.PasswordFile, wholePath)},
		}},
		{name: "unsafeFilePermissions", preset: "false", text: put(&c.UnsafeFilePermissions, scalar.ParseBool)},
	}
}

// put takes a text for one value, and add for a list of them, which has none for a
// text that was refused.
func put[T any](into *T, read func(string) (T, error)) func(string) error {
	return func(text string) (err error) {
		*into, err = read(text)
		return err
	}
}

func add[T any](into *[]T, read func(string) (T, error)) func(string) error {
	return func(text string) error {
		one, err := read(text)
		if err == nil {
			*into = append(*into, one)
		}
		return err
	}
}

// addNamed takes a key with its text for one of a list.
func addNamed[T any](into *[]T, read func(name, text string) (T, error)) func(name, text string) error {
	return func(name, text string) error {
		return add(into, func(text string) (T, error) { return read(name, text) })(text)
	}
}

// more adds one to a list and gives the fields of the new one.
func more[T any](into *[]T, fields func(*T) []field) func() []field {
	return func() []field {
		*into = append(*into, *new(T))
		return fields(&(*into)[len(*into)-1])
	}
}

func oneOf[T ~string](into *T, all ...T) func(string) error {
	return func(text string) error {
		var words []string
		for _, one := range all {
			if string(one) == text {
				*into = one
				return nil
			}
			words = append(words, string(one))
		}
		return errors.New("it has to be " + strings.Join(words, " or "))
	}
}

func thisVersion(text string) error { return oneOf(new(string), APIVersion)(text) }

// asWritten takes a text that others give its form to, such as the name of a runner
// group. In quotes a space may stand at its end, where nobody sees it.
func asWritten(text string) (string, error) {
	if strings.TrimSpace(text) != text {
		return "", errors.New("it begins or ends with a space")
	}
	return text, nil
}

func ipv4Range(text string) (netip.Prefix, error) {
	one, err := netip.ParsePrefix(text)
	if err != nil { // it has the text, which may be anything
		return netip.Prefix{}, errors.New("it has to be a range of IPv4, as in 10.0.5.0/24, or 10.0.5.10/32 for one address")
	}
	return one, egress.CheckRange(one)
}
