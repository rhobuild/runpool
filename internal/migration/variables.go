// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package migration

import (
	"fmt"
	"slices"
	"strings"
)

// envVar is a variable of the environment that 1.x reads, and what takes its place in version 2. Locates
// is for one by which 1.x finds its configuration, its state or its target.
type envVar struct {
	name, replacement string
	locates           bool
}

// envVarsV1 are all those of 1.x. StateDir is the state volume of version 2.
func envVarsV1(stateDir string) []envVar {
	return []envVar{
		{name: "RUNPOOL_CONFIG_FILE", replacement: "nothing: the configuration is /etc/runpool/config.yaml, or the file that --config names", locates: true},
		{name: "RUNPOOL_STATE_DIR", replacement: "nothing: version 2 has its state in " + stateDir + ", and that of 1.x is in the folder that this variable names", locates: true},
		{name: "RUNPOOL_GITHUB_URL", replacement: "targets[].urls", locates: true},
		{name: "RUNPOOL_GITHUB_TOKEN", replacement: "credentials[].githubTokenFile, which names a file with the token in it"},
		{name: "RUNPOOL_GITHUB_TOKEN_FILE", replacement: "credentials[].githubTokenFile"},
		{name: "RUNPOOL_CREDENTIAL_FILE_PERMISSIONS", replacement: "nothing for a file that its owner alone may read, and credentials[].unsafeFilePermissions for any other"},
		{name: "RUNPOOL_GITHUB_RUNNER_GROUP", replacement: "targets[].runnerGroup"},
		{name: "RUNPOOL_HOST_TOPOLOGY", replacement: "nothing: the reserve is asked for on every machine"},
		{name: "RUNPOOL_HOST_RESERVE_CPU", replacement: "reserve.cpu"},
		{name: "RUNPOOL_HOST_RESERVE_MEMORY", replacement: "reserve.memory"},
		{name: "RUNPOOL_HOST_RESERVE_SWAP", replacement: "reserve.swap"},
		{name: "RUNPOOL_HOST_RESERVE_FREE_DISK", replacement: "reserve.freeDisk"},
		{name: "RUNPOOL_TIER", replacement: "profiles[].name, which is the whole word that a job asks for: runpool-standard for the tier standard"},
		{name: "RUNPOOL_PARALLELISM", replacement: "nothing: as many jobs run at once as the machine has room for beside its reserve"},
		{name: "RUNPOOL_LOG_LEVEL", replacement: "log.level"},
		{name: "RUNPOOL_NETWORK_PROFILE", replacement: "nothing for public-internet-only, and network.unsafePrivateNetworks for unsafe-open-egress"},
		{name: "RUNPOOL_CAPSULE_IMAGE", replacement: "nothing: the image of Runpool has all that it puts beside a job. The one in profiles[].image is another, in which the job runs"},
	}
}

// findEnvVars gives which of these variables an environment has, each by the name that it
// has there. One that is set and empty is among them: it does nothing today, and would
// stop the start on the day that somebody fills it. Capitals make no other name, since on
// Windows they do not. Nothing looks at a value, which may be a token.
func findEnvVars(environ []string, known []envVar) []envVar {
	var found []envVar
	for _, v := range known {
		seen := map[string]bool{}
		for _, entry := range environ {
			name, _, _ := strings.Cut(entry, "=")
			if strings.EqualFold(name, v.name) && !seen[name] {
				seen[name] = true
				found = append(found, envVar{name, v.replacement, v.locates})
			}
		}
	}
	return found
}

// mayRunElsewhere says whether 1.x may be on the machine with nothing of it in the volume
// of version 2: it starts by a variable that names its file or the address of its
// target, and another one may put its state in any folder. Nothing here looks there.
func mayRunElsewhere(found []envVar) bool {
	return slices.ContainsFunc(found, func(v envVar) bool { return v.locates })
}

// stepRemoveEnvVars is the step for the variables that were found, or none.
func stepRemoveEnvVars(found []envVar) []string {
	if len(found) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString(`Take each of these variables out of what gives it to the container: compose.yaml, a
   file that it names, or the platform that runs it. Below each is what takes its place
   in config.yaml:
`)
	for _, v := range found {
		fmt.Fprintf(&b, "\n       %s\n           %s", v.name, v.replacement)
	}
	return []string{b.String()}
}
