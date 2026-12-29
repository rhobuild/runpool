// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package translate

import (
	"regexp"
	"strings"
	"text/template"
	"time"
)

// layout writes a configuration, each thing with what the old file could not say of it.
var layout = template.Must(template.New("").Funcs(template.FuncMap{"text": text, "spell": spell}).Parse(
	`# Translated from a configuration of Runpool 1.x by runpool migrate.
apiVersion: runpool.rhobuild.com/v2

# The wall between a job and this machine. "none" is the only value so far, and
# with it a job is as strong as root here.
isolation: {{.Isolation}}

# What jobs never get. As many run at once as fit beside it.
reserve:
  cpu: {{.Reserve.CPU}}
  memory: {{.Reserve.Memory}}
  swap: {{.Reserve.Swap}}
  freeDisk: {{.Reserve.FreeDisk}}
{{- with .EveryProfile.AllowPrivateCIDRs}}

# What every profile has, beside its own.
everyProfile:
  # Private addresses that a job may reach. The others are closed, but for what
  # unsafePrivateNetworks opens. This machine itself, the networks of its Docker
  # and what a cloud serves to it stay closed also in a range that has them: each
  # needs an entry of its own. A profile may have a list too, for its jobs alone.
  allowPrivateCIDRs:
{{- range .}}
    - {{.}}
{{- end}}
{{- end}}

# The machines that a job may ask for, one for each word by which it asked for a
# tier. "name" is the exact word of a profile: a job that writes it in runs-on gets
# this one and no other. "labels" are words that are true of it, and others may
# have them too.
profiles:
{{- range .Profiles}}
  - name: {{text .Name}}
{{- with .Labels}}
    labels:
{{- range .}}
      - {{text .}}
{{- end}}
{{- end}}
    cpu: {{.CPU}}
    memory: {{.Memory}}
    swap: {{.Swap}}
    pids: {{.PIDs}}
    jobTimeout: {{spell .JobTimeout}}
{{- end}}

# Who may ask, and for which profiles. "unsafePublicRepositories: true" lets the
# pull request of any stranger run on this machine.
targets:
{{- range .Targets}}
  - urls:
{{- range .URLs}}
      - {{text .URL}}
{{- end}}
{{- with .RunnerGroup}}
    runnerGroup: {{text .}}
{{- end}}
    credential: {{text .Credential}}
    profiles:
{{- range .Profiles}}
      - {{text .}}
{{- end}}
    cacheVolume: {{.CacheVolume}}
    unsafePublicRepositories: {{.UnsafePublicRepositories}}
{{- end}}

# Each file has one secret and nothing else. "unsafeFilePermissions: true" accepts
# one that other accounts of this machine can read or change.
credentials:
{{- range .Credentials}}
  - name: {{text .Name}}
{{- with .GitHubTokenFile}}
    githubTokenFile: {{text .}}
{{- else}}
    githubApp:
      clientID: {{text .GitHubApp.ClientID}}
      installationID: {{.GitHubApp.InstallationID}}
      privateKeyFile: {{text .GitHubApp.PrivateKeyFile}}
{{- end}}
    unsafeFilePermissions: {{.UnsafeFilePermissions}}
{{- end}}

# The volumes of the repositories that have "cacheVolume: true".
cacheVolumes:
  maxSize: {{.CacheVolumes.MaxSize}}
  maxSizePerRepository: {{.CacheVolumes.MaxSizePerRepository}}
  unusedFor: {{spell .CacheVolumes.UnusedFor}}

# How long the record of a job that ended is kept. A zero keeps none.
history:
  maxAge: {{spell .History.MaxAge}}

log:
  level: {{.Log.Level}}
  format: {{.Log.Format}}

# A job reaches the internet by any port.
network:
{{- with .Network.DenyCIDRs}}
  # What no job reaches, whatever a profile allows.
  denyCIDRs:
{{- range .}}
    - {{.}}
{{- end}}
{{- end}}
  # "true" opens private networks, and those that this machine is on, to every job.
  unsafePrivateNetworks: {{.Network.UnsafePrivateNetworks}}
`))

// plain is a text that YAML takes as it is, and no other text begins or ends one.
var plain = regexp.MustCompile(`^[A-Za-z0-9/]([A-Za-z0-9/._:-]*[A-Za-z0-9/._-])?$`)

// text writes a text in quotes when YAML could take it for something else.
func text(one string) string {
	if plain.MatchString(one) && !strings.EqualFold(one, "null") {
		return one
	}
	return "'" + strings.ReplaceAll(one, "'", "''") + "'"
}

// spell writes a time as version 2 reads it, which has whole seconds. A part of one is a whole one more,
// so nothing ends before it did.
func spell(d time.Duration) string {
	one := (d + time.Second - 1).Truncate(time.Second).String()
	if strings.HasSuffix(one, "m0s") {
		one = strings.TrimSuffix(one, "0s")
	}
	if strings.HasSuffix(one, "h0m") {
		one = strings.TrimSuffix(one, "0m")
	}
	return one
}
