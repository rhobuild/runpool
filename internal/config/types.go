// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package config reads the configuration of Runpool 2, which is one file. Each
// thing is said in one place of it, a zero is a zero, and a field that is absent
// has the default that its line in the table of fields says.
//
// It judges each field by itself, and then what each says against the others. From
// 2.0.0 on a refusal may leave and none is added, or a file that was read would be
// refused. No refusal repeats a text of the file but for a range of addresses, since
// any other may be a secret in a field that is not for one.
package config

import (
	"net/netip"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/config/scalar"
)

// APIVersion is what a file of this version says of itself.
const APIVersion = "runpool.rhobuild.com/v2"

// File is all that a configuration says, with its defaults. What a list has is in
// the order of the file.
type File struct {
	Isolation Isolation
	Reserve   Reserve
	// EveryProfile is as the file has it. Each profile has it inside already.
	EveryProfile Shared
	Profiles     []Profile
	Targets      []Target
	Credentials  []Credential
	CacheVolumes CacheVolumes
	History      History
	Log          Log
	Network      Network
	// Warnings are what the file may say and a person has to know, in its order.
	Warnings document.Problems
}

// Isolation is the wall between a job and the machine.
type Isolation string

// None is the only wall that is accepted so far.
const None Isolation = "none"

// Reserve is what jobs never get.
type Reserve struct {
	CPU                    scalar.Processors
	Memory, Swap, FreeDisk scalar.Size
}

// Shared is what a profile may have and every profile may have too.
type Shared struct {
	Labels            []string
	Env               []Variable
	Files             []Placed
	AllowPrivateCIDRs []netip.Prefix
}

// Variable is one of the environment of a job. Its value may be empty.
type Variable struct{ Name, Value string }

// Placed is a file for a job: where it goes there, and its name in the folder of
// files that is beside the configuration.
type Placed struct {
	Path, Name string
	Where
}

// Where is the place at which the configuration says something, for what is found wrong
// only once the machine is looked at. No refusal has another name for it, since a name
// may be a secret that was written in a wrong place.
type Where struct {
	Place document.Place
	Field string
}

func (w Where) wrong(what string) document.Problem {
	return document.Problem{Place: w.Place, Field: w.Field, What: what}
}

// Profile is the whole description of a job's machine. Its variables and files are
// in the order of their names, whatever the order of the file. Its labels and ranges
// are as they were written, and those of every profile come first.
type Profile struct {
	Name string
	Where
	Shared
	CPU          scalar.Processors
	Memory, Swap scalar.Size // the swap is beside the memory and not in it
	PIDs         int64
	JobTimeout   time.Duration
	// Image is empty for the one that Runpool chooses, and ImageCredential when
	// anybody may pull it.
	Image, ImageCredential string
}

// Target is who may ask for a job, and for which profiles.
type Target struct {
	URLs                                  []address.Address
	RunnerGroup                           string // empty for repositories
	Credential                            string
	Profiles                              []string
	CacheVolume, UnsafePublicRepositories bool
}

// Credential has one of three forms, and the other two are empty. It says where a
// secret is and never has one.
type Credential struct {
	Name                  string
	GitHubTokenFile       string
	GitHubApp             GitHubApp
	Registry              Registry
	UnsafeFilePermissions bool
}

// GitHubApp is an App of GitHub at one of its installations.
type GitHubApp struct {
	ClientID       string
	InstallationID int64
	PrivateKeyFile string
}

// Registry is an account at a registry of images.
type Registry struct{ Username, PasswordFile string }

// CacheVolumes bounds what stays between the jobs of the repositories.
type CacheVolumes struct {
	MaxSize, MaxSizePerRepository scalar.Size
	UnusedFor                     time.Duration
}

// History bounds what is kept of the runners that ended. A zero keeps nothing.
type History struct{ MaxAge time.Duration }

// Log is what the controller tells and how.
type Log struct {
	Level  LogLevel
	Format LogFormat
}

type (
	LogLevel  string
	LogFormat string
)

const (
	LevelDebug LogLevel  = "debug"
	LevelInfo  LogLevel  = "info"
	LevelWarn  LogLevel  = "warn"
	LevelError LogLevel  = "error"
	FormatJSON LogFormat = "json"
	FormatText LogFormat = "text"
)

// Network is what no job reaches, and whether Runpool closes the private networks
// by itself.
type Network struct {
	DenyCIDRs             []netip.Prefix
	UnsafePrivateNetworks bool
}
