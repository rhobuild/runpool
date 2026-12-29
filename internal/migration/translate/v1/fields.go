// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package v1

import "strings"

// fields are those of a configuration of 1.x, by their paths, each with why version 2 has none for
// it. One with nothing here has a place there, or is told by what looks for it.
var fields = map[string]string{
	"apiVersion":                          "",
	"kind":                                "there is one kind of file",
	"instance.name":                       "an instance gets a name of its own, which the state has",
	"host.topology":                       "the reserve and the runner groups are always written, and nothing else hangs on it",
	"host.reserve.cpu":                    "",
	"host.reserve.memory":                 "",
	"host.reserve.swap":                   "",
	"host.reserve.freeDisk":               "",
	"scheduling.parallelism":              reasonParallelism,
	"scheduling.retryBudget":              "a start that fails is tried again after a wait, and no number ends that",
	"targets[].id":                        "nothing names an entry of targets",
	"targets[].url":                       "",
	"targets[].credential":                "",
	"targets[].cache.enabled":             "",
	"targets[].cache.generation":          "it began a cache anew, and version 2 begins with none of those of 1.x",
	"targets[].runnerGroup":               "",
	"targets[].tiers[].tier":              "",
	"targets[].tiers[].scaleSetName":      "",
	"credentials[].id":                    "",
	"credentials[].type":                  "",
	"credentials[].filePermissions":       "",
	"credentials[].tokenEnv":              "",
	"credentials[].tokenFile":             "",
	"credentials[].clientID":              "",
	"credentials[].installationID":        "",
	"credentials[].privateKeyEnv":         "",
	"credentials[].privateKeyFile":        "",
	"tiers[].id":                          "",
	"tiers[].parallelism":                 reasonParallelism,
	"tiers[].resources.cpu":               "",
	"tiers[].resources.memory":            "",
	"tiers[].resources.swap":              "",
	"tiers[].resources.pids":              "",
	"tiers[].jobTimeout":                  "",
	"tiers[].capsuleImage":                "",
	"cache.storage.mode":                  "a cache is always a volume",
	"cache.global.maxManagedBytes":        "",
	"cache.global.highWatermarkPercent":   reasonWatermark,
	"cache.global.lowWatermarkPercent":    reasonWatermark,
	"cache.global.softEmergencyFreeBytes": "",
	"cache.global.hardEmergencyFreeBytes": "reserve.freeDisk is the one limit of the disk",
	"cache.defaults.repositoryMaxBytes":   "",
	"cache.defaults.unusedTTL":            "",
	"retention.leaseHistory":              "",
	"observability.log.format":            "",
	"observability.log.level":             "",
	"observability.metrics.enabled":       "there are no metrics",
	"network.profile":                     "",
	"network.ipv6":                        "a job never has IPv6",
	"network.dns.mode":                    "a job always asks its gateway for names",
	"network.allowPrivateCIDRs[]":         "",
	"network.denyCIDRs[]":                 "",
}

const (
	reasonParallelism = "only the room beside the reserve says how many jobs run at once"
	reasonWatermark   = "cacheVolumes.maxSize is the one size that the volumes have together"
)

// FieldNames are the names of all the fields of 1.x. The path of a problem may show these, and no other key.
func FieldNames() (names []string) {
	for path := range fields {
		names = append(names, strings.Split(strings.ReplaceAll(path, "[]", ""), ".")...)
	}
	return names
}
