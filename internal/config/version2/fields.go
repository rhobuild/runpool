// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"errors"
	"net/netip"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/config/scalar"
)

// field is one field of a mapping. The table of them is the one place that says
// which there are, which have to be there and what the others say when they are
// not. One of the last five says what is written in it, and takes it.
type field struct {
	name     string
	required bool   // when its mapping is there
	preset   string // its default, as a file would say it
	empty    bool   // a text in it may be ""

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
		{name: "labels", texts: add(&s.Labels, asWritten)},
		{name: "env", empty: true, pairs: func(name, text string) error {
			s.Env = append(s.Env, Variable{name, text})
			return nil
		}},
		{name: "files", pairs: func(path, name string) error {
			s.Files = append(s.Files, Placed{path, name})
			return nil
		}},
		{name: "allowPrivateCIDRs", texts: add(&s.AllowPrivateCIDRs, ipv4Range)},
	}
}

func (p *Profile) fields() []field {
	return append([]field{
		{name: "name", required: true, text: put(&p.Name, asWritten)},
		{name: "cpu", required: true, text: put(&p.CPU, scalar.Positive(scalar.ParseProcessors))},
		{name: "memory", required: true, text: put(&p.Memory, scalar.Positive(scalar.ParseSize))},
		{name: "swap", preset: "0B", text: put(&p.Swap, scalar.ParseSize)},
		{name: "pids", preset: "1024", text: put(&p.PIDs, scalar.Positive(scalar.ParseWhole))},
		{name: "jobTimeout", preset: "8h", text: put(&p.JobTimeout, scalar.Positive(scalar.ParseDuration))},
		{name: "image", text: put(&p.Image, asWritten)},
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
		{name: "name", required: true, text: put(&c.Name, asWritten)},
		{name: "githubTokenFile", text: put(&c.GitHubTokenFile, asWritten)},
		{name: "githubApp", block: []field{
			{name: "clientID", required: true, text: put(&c.GitHubApp.ClientID, asWritten)},
			{name: "installationID", required: true, text: put(&c.GitHubApp.InstallationID, scalar.Positive(scalar.ParseWhole))},
			{name: "privateKeyFile", required: true, text: put(&c.GitHubApp.PrivateKeyFile, asWritten)},
		}},
		{name: "registry", block: []field{
			{name: "username", required: true, text: put(&c.Registry.Username, asWritten)},
			{name: "passwordFile", required: true, text: put(&c.Registry.PasswordFile, asWritten)},
		}},
		{name: "unsafeFilePermissions", preset: "false", text: put(&c.UnsafeFilePermissions, scalar.ParseBool)},
	}
}

// put takes a text for one value, and add for a list of them.
func put[T any](into *T, read func(string) (T, error)) func(string) error {
	return func(text string) (err error) {
		*into, err = read(text)
		return err
	}
}

func add[T any](into *[]T, read func(string) (T, error)) func(string) error {
	return func(text string) error {
		one, err := read(text)
		*into = append(*into, one)
		return err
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

func asWritten(text string) (string, error) { return text, nil }

func ipv4Range(text string) (netip.Prefix, error) {
	one, err := netip.ParsePrefix(text)
	switch {
	case err != nil || !one.Addr().Is4(): // its error has the text
		return netip.Prefix{}, errors.New("it has to be a range of IPv4, as in 10.0.5.0/24, or 10.0.5.10/32 for one address")
	case one != one.Masked():
		return netip.Prefix{}, errors.New("a range has to begin with its first address: write that one, or /32 for the address alone")
	}
	return one, nil
}
