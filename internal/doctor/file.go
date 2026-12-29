// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package doctor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller/account"
)

// File is a configuration, as whoever starts a controller gives it.
type File struct {
	Path         string
	Folder       string // of the state, which may be that of version 1
	Architecture string
	Environ      []string
}

// Look reads the configuration and each file that it names, and asks nothing of Docker, GitHub or a
// registry. It tells each finding as soon as it has it, and what is wrong with one file hides nothing of
// the others. It gives nil for a configuration that is refused, or that its disk does not give, and for the
// files of its profiles when their disk gives none.
func (f File) Look(ctx context.Context, tell func(Finding)) (read *config.File, files []config.Files) {
	const file = "the configuration"
	read, err := fromDisk(ctx, func(context.Context) (*config.File, error) {
		return config.Load(f.Path, f.Folder, f.Architecture, f.Environ)
	})
	if errors.Is(err, errSilent) {
		tell(Finding{NotLookedAt, file, fmt.Sprintf("%v for %s, or for %s, where the state is", err, f.Path, f.Folder)})
		return nil, nil
	}
	if err != nil {
		tell(Finding{Bad, file, err.Error()})
		return nil, nil
	}
	tell(Finding{Good, file, f.Path + " is read whole, and nothing in it is refused"})
	for _, one := range read.Warnings {
		tell(Finding{Warning, file, one.String()})
	}
	if read.Isolation == config.None {
		tell(Finding{Warning, "the isolation", "with isolation: none a job is as strong as root on this machine: " +
			"take jobs here only from repositories whose workflows you would run on it yourself"})
	}
	if read.Network.UnsafePrivateNetworks {
		tell(Finding{Warning, "the networks", "with network.unsafePrivateNetworks: true the jobs of every profile reach the private networks and those that " +
			"this machine is on, though not the machine itself: name in network.denyCIDRs each network that they have to stay out of"})
	}
	var hosts []string
	for _, t := range read.Targets {
		for _, a := range t.URLs {
			if !address.GitHubRuns(a.Host) && !slices.Contains(hosts, a.Host) {
				hosts = append(hosts, a.Host)
				tell(Finding{Warning, "the server " + a.Host, "GitHub does not run it, and the credentials of its addresses go there: make sure that it is the GitHub Enterprise Server that you mean"})
			}
		}
	}
	words(read, f.Architecture, tell)
	files, err = fromDisk(ctx, func(context.Context) ([]config.Files, error) { return read.ReadFiles(f.Path), nil })
	if err != nil {
		tell(Finding{NotLookedAt, "the files for the jobs", err.Error()})
	}
	for i, one := range files {
		about := "the profile " + read.Profiles[i].Name
		if one.Err != nil {
			tell(Finding{Bad, about, "it gets no job, since a file for its jobs cannot be used\n" + one.Err.Error()})
		} else if len(one.Contents) > 0 {
			tell(Finding{Good, about, "each file for its jobs can be read"})
		}
	}
	accounts := account.New(read.Credentials, "doctor", nil, slog.New(slog.DiscardHandler))
	defer accounts.Close()
	for _, one := range read.Credentials {
		about := "the credential " + one.Name
		if err := accounts.Check(ctx, one.Name); err != nil {
			tell(Finding{Bad, about, err.Error()})
		} else {
			tell(Finding{Good, about, "its file can be read, and has a secret in it"})
		}
	}
	return read, files
}
