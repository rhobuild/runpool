// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package migration

import (
	"fmt"
	"slices"
	"strings"
)

// variable is one that 1.x reads, and what takes its place in version 2. Finds is for
// one by which 1.x finds its configuration or its state.
type variable struct {
	name, now string
	finds     bool
}

// variables are all of them. Dir is the state volume of version 2.
func variables(dir string) []variable {
	return []variable{
		{name: "RUNPOOL_CONFIG_FILE", now: "nothing: the configuration is /etc/runpool/config.yaml, or the file that --config names", finds: true},
		{name: "RUNPOOL_STATE_DIR", now: "nothing: version 2 has its state in " + dir + ", and that of 1.x is in the folder that this variable names", finds: true},
		{name: "RUNPOOL_GITHUB_URL", now: "targets[].urls", finds: true},
		{name: "RUNPOOL_GITHUB_TOKEN", now: "credentials[].githubTokenFile, which names a file with the token in it"},
		{name: "RUNPOOL_GITHUB_TOKEN_FILE", now: "credentials[].githubTokenFile"},
		{name: "RUNPOOL_CREDENTIAL_FILE_PERMISSIONS", now: "nothing for a file that its owner alone may read, and credentials[].unsafeFilePermissions for any other"},
		{name: "RUNPOOL_GITHUB_RUNNER_GROUP", now: "targets[].runnerGroup"},
		{name: "RUNPOOL_HOST_TOPOLOGY", now: "nothing: the reserve is asked for on every machine"},
		{name: "RUNPOOL_HOST_RESERVE_CPU", now: "reserve.cpu"},
		{name: "RUNPOOL_HOST_RESERVE_MEMORY", now: "reserve.memory"},
		{name: "RUNPOOL_HOST_RESERVE_SWAP", now: "reserve.swap"},
		{name: "RUNPOOL_HOST_RESERVE_FREE_DISK", now: "reserve.freeDisk"},
		{name: "RUNPOOL_TIER", now: "profiles[].name, which is the whole word that a job asks for: runpool-standard for the tier standard"},
		{name: "RUNPOOL_PARALLELISM", now: "nothing: as many jobs run at once as the machine has room for beside its reserve"},
		{name: "RUNPOOL_LOG_LEVEL", now: "log.level"},
		{name: "RUNPOOL_NETWORK_PROFILE", now: "nothing for public-internet-only, and network.unsafePrivateNetworks for unsafe-open-egress"},
		{name: "RUNPOOL_CAPSULE_IMAGE", now: "nothing: the image of Runpool has all that it puts beside a job. The one in profiles[].image is another, in which the job runs"},
	}
}

// still gives the variables of 1.x that an environment has, each by the name that it
// has there. One that is set and empty is among them: it does nothing today, and would
// stop the start on the day that somebody fills it. Capitals make no other name, since on
// Windows they do not. Nothing looks at a value, which may be a token.
func still(environ []string, all []variable) []variable {
	var found []variable
	for _, known := range all {
		seen := map[string]bool{}
		for _, one := range environ {
			name, _, _ := strings.Cut(one, "=")
			if strings.EqualFold(name, known.name) && !seen[name] {
				seen[name] = true
				found = append(found, variable{name, known.now, known.finds})
			}
		}
	}
	return found
}

// mayBeElsewhere says whether 1.x may be on the machine with nothing of it in the volume
// of version 2: it starts by a variable that names its file or the address of its
// target, and another one may put its state in any folder. Nothing here looks there.
func mayBeElsewhere(old []variable) bool {
	return slices.ContainsFunc(old, func(one variable) bool { return one.finds })
}

// takeAway is the step for the variables that were found, or none.
func takeAway(found []variable) []string {
	if len(found) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString(`Take each of these variables out of what gives it to the container: compose.yaml, a
   file that it names, or the platform that runs it. Below each is what takes its place
   in config.yaml:
`)
	for _, one := range found {
		fmt.Fprintf(&b, "\n       %s\n           %s", one.name, one.now)
	}
	return []string{b.String()}
}
