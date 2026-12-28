// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"strings"
	"testing"
)

// TestAJobKeepsWhatIsNotTheOperators: the variables and the places of a job that the
// runner, Docker or Runpool fill.
func TestAJobKeepsWhatIsNotTheOperators(t *testing.T) {
	const (
		filled   = " is filled by Linux, Docker or Runpool, and no file goes there"
		aFile    = "it has to be a name in the folder files, or a path from there on, with no / at its ends and no // , . or .. in it"
		longName = "a name in it has more than 255 bytes, and Linux takes no longer one"
		most     = 128 << 10 // of a variable with its name, = and the byte that ends it
	)
	deep := func(bytes int) string {
		return strings.Repeat("/"+strings.Repeat("a", 254), 16) + "/" + strings.Repeat("a", bytes-16*255-1)
	}
	env := func(pairs string) string { return changed(t, "memory: 2GiB}", "memory: 2GiB, env: {"+pairs+"}}") }
	files := func(pairs string) string { return changed(t, "memory: 2GiB}", "memory: 2GiB, files: {"+pairs+"}}") }
	every := func(field, pairs string) string { return "everyProfile: {" + field + ": {" + pairs + "}}\n" }
	cases := map[string]judged{
		"a variable that is too long": {
			env("A: »" + strings.Repeat("a", most-2)), "profiles[0].env.?: with its name it has more than 128 KiB, and Linux starts no program with it",
		},
		"a PATH that is too long for the Docker of a job": {
			env("PATH: »" + strings.Repeat("/", most-len("PATH=/runpool/bin:"))),
			"profiles[0].env.?: with its name, and with /runpool/bin before it for Docker, it has more than 128 KiB, and Linux starts no program with it",
		},
		"a wrong place with a wrong name": {files("»/run/a: »a/"), "profiles[0].files.?: /run" + filled + "\nprofiles[0].files.?: " + aFile},
		"a file inside another":           {files("/opt/a: a, »/opt/a/b/c: c"), "profiles[0].files.?: line 5 puts a file at a folder of this place"},
		"a file inside one that every profile has": {
			files("»/opt/a/b: b") + every("files", "/opt/a: a"), "profiles[0].files.?: line 13 puts a file at a folder of this place",
		},
		"a file around one that every profile has": {
			files("»/opt/a: a") + every("files", "/opt/a/b: b"), "profiles[0].files.?: line 13 puts a file inside this place, which would have to be a folder",
		},
		// Here the profile has one of the two again, and it is told where they stand first.
		"a file around one, which every profile has": {
			files("/opt/a: a") + every("files", "/opt/a: a, »/opt/a/b: b"), "everyProfile.files.?: line 13 puts a file at a folder of this place",
		},
		"a place that is too long":             {files("»" + deep(4096) + ": a"), "profiles[0].files.?: it has more than 4095 bytes, and Linux takes no longer path"},
		"a place with a name that is too long": {files("»/opt/" + strings.Repeat("a", 256) + "/b: a"), "profiles[0].files.?: " + longName},
		"a name that is too long":              {files("/opt/a: »" + strings.Repeat("a", 256)), "profiles[0].files.?: " + longName},
	}
	for name, told := range map[string]string{
		"9A":                             "the name of a variable has letters from A to Z, digits and _, and begins with no digit",
		"actions_runner_input_jitconfig": "GitHub's runner takes its own options from the variables that begin with ACTIONS_RUNNER_INPUT_",
		"GITHUB_TOKEN":                   "the variables that begin with GITHUB_ are those that GitHub gives to a job",
		"RUNPOOL_CACHE":                  "the variables that begin with RUNPOOL_ are of Runpool itself",
		"runner_tool_cache": "the variables that begin with RUNNER_ are given to a job by GitHub's runner, or to the runner by Runpool, " +
			"but for RUNNER_TOOL_CACHE",
		"docker_host": "it says where Docker is and how to reach it, and each job has a Docker of its own at the usual place",
	} {
		cases["the variable "+name] = judged{two + every("env", "»"+name+": a"), "everyProfile.env.?: " + told}
	}
	for place, told := range map[string]string{
		"/opt/../a":  "it has to be the whole path of a file, which begins with / and has no // and no . or .. in it",
		"'/opt/a '":  "it begins or ends with a space",
		"/etc/hosts": "/etc/hosts" + filled, "/var/run/docker.sock": "/var/run" + filled, "/runpool/helper": "/runpool" + filled,
		"/cache/a": "/cache" + filled, "/var/lib/docker/a": "/var/lib/docker" + filled, "/var": "it is a folder, since /var/run is in it",
		"/etc/passwd": "/etc/passwd says who the users of the image are, and a job runs as the one that the image names there: change it in the image",
	} {
		cases["the place "+place] = judged{two + every("files", "»"+place+": a"), "everyProfile.files.?: " + told}
	}
	for _, name := range []string{"/a", "../a", "."} {
		cases["the name "+name] = judged{files("/opt/a: »" + name), "profiles[0].files.?: " + aFile}
	}
	refusals(t, cases)
	for name, file := range map[string]string{
		"variables":             env("http_proxy: a, HTTP_PROXY: b, RUNNER_TOOL_CACHE: /opt/tools, DOCKER_CONFIG: /opt/docker, ACTIONS_RUNNER_HOOK_JOB_STARTED: /opt/a"),
		"the longest variables": env("A: " + strings.Repeat("a", most-3) + ", PATH: " + strings.Repeat("/", most-len("PATH=/runpool/bin:")-1)),
		"files":                 files("/opt/a: b, /opt/ab: a, /etc/hosts.allow: e, /var/lib/dockerfile: a, "+deep(4095)+": "+strings.Repeat("a", 255)) + every("files", "/opt/a: a"),
	} {
		t.Run(name, func(t *testing.T) { accepted(t, judged{file: file}) })
	}
}

// TestAnImageSaysWhichItIs, and what is said of it does not have its name.
func TestAnImageSaysWhichItIs(t *testing.T) {
	image := func(name string) string { return changed(t, "memory: 2GiB}", "memory: 2GiB, image: "+name+"}") }
	digest := "sha256:" + strings.Repeat("a1", 32)
	refusals(t, map[string]judged{
		"no tag": {
			image("»ghcr.io/example-company/ci"),
			"profiles[0].image: it has no tag and no digest, and whoever takes it for latest does not say so: write the one that it is",
		},
		"no name": {
			image("»'https://ghcr.io/example-company/ci:1'"),
			"profiles[0].image: it has to be the name of an image with its tag or its digest, as in ghcr.io/owner/name:1.0",
		},
		"an ID": {
			image("»" + digest),
			"profiles[0].image: it is the ID of an image on one machine, and no registry knows it: write its name with its tag or its digest",
		},
		"a short digest": {image("»example/ci@sha256:a1"), "profiles[0].image: its digest has to be sha256: and 64 digits from 0 to f"},
	})
	for _, name := range []string{"ci:1", "localhost:5000/ci:1@" + digest, "example/sha256:1"} {
		accepted(t, judged{file: image(name)})
	}
}

// TestANetworkIsOpenedOnceAndNotAgainstADenial, whether one profile opens it or every one.
func TestANetworkIsOpenedOnceAndNotAgainstADenial(t *testing.T) {
	allow := func(ranges string) string {
		return changed(t, "memory: 2GiB}", "memory: 2GiB, allowPrivateCIDRs: ["+ranges+"]}")
	}
	const denied, every = "network: {denyCIDRs: [10.9.0.0/16, 10.0.0.0/16]}\n", "everyProfile: {allowPrivateCIDRs: [10.0.8.20/31]}\n"
	refusals(t, map[string]judged{
		"inside a denied range, for every profile": {
			two + strings.Replace(every, "[", "[»", 1) + denied,
			"everyProfile.allowPrivateCIDRs[0]: 10.0.8.20/31 cannot be allowed: 10.0.0.0/16 is denied, and that wins (line 14)",
		},
		"the denied range itself": {
			allow("10.1.0.0/24, »10.0.0.0/16") + denied, "profiles[0].allowPrivateCIDRs[1]: 10.0.0.0/16 cannot be allowed: 10.0.0.0/16 is denied, and that wins (line 13)",
		},
		"inside a half of all addresses": {
			allow("»10.0.8.0/24") + "network: {denyCIDRs: [0.0.0.0/1]}\n", "profiles[0].allowPrivateCIDRs[0]: 10.0.8.0/24 cannot be allowed: 0.0.0.0/1 is denied, and that wins (line 13)",
		},
		"more than anybody means": {
			allow("»8.0.0.0/6"), "profiles[0].allowPrivateCIDRs[0]: 8.0.0.0/6 cannot be allowed: it would open the whole of 10.0.0.0/8 with it",
		},
		"in a profile and in every": {allow("»10.0.8.20/31") + every, "profiles[0].allowPrivateCIDRs[0]: line 13 has it already"},
		"denied twice":              {two + "network: {denyCIDRs: [10.9.0.0/16, »10.9.0.0/16]}\n", "network.denyCIDRs[1]: line 13 has it already"},
	})
	accepted(t, judged{file: allow("10.0.0.0/8, 10.1.0.0/16") + "network: {denyCIDRs: [10.9.0.0/16], unsafePrivateNetworks: true}\n"})
}

// TestASizeFitsWhatItIsOf: the gateway of its job, the limits of Linux and of GitHub,
// and the volumes together.
func TestASizeFitsWhatItIsOf(t *testing.T) {
	const (
		least = " at least, for the job and its gateway together"
		life  = "it has to be from 1m to 120h, which is when GitHub ends any job"
	)
	small := func(cpu, rest string) string { return changed(t, "cpu: 1, memory: 2GiB}", "cpu: "+cpu+", "+rest+"}") }
	const one, all = "cacheVolumes.maxSizePerRepository: ", "cacheVolumes.maxSize: "
	refusals(t, map[string]judged{
		"processors":     {small("»0.999999999", "memory: 2GiB"), "profiles[0].cpu: it has to be 1" + least},
		"memory":         {small("1", "memory: »671088639B"), "profiles[0].memory: it has to be 640MiB" + least},
		"processes":      {small("1", "memory: 2GiB, pids: »383"), "profiles[0].pids: it has to be 384" + least},
		"many processes": {small("1", "memory: 2GiB, pids: »4194305"), "profiles[0].pids: it is over 4194304, the largest limit that Linux takes"},
		"no life":        {small("1", "memory: 2GiB, jobTimeout: »0h"), "profiles[0].jobTimeout: " + overZero},
		"a short life":   {small("1", "memory: 2GiB, jobTimeout: »59s"), "profiles[0].jobTimeout: " + life},
		"a long life":    {small("1", "memory: 2GiB, jobTimeout: »120h1s"), "profiles[0].jobTimeout: " + life},
		"no volumes":     {two + "cacheVolumes: {maxSize: »0B, maxSizePerRepository: »0B}\n", all + overZero + "\n" + one + overZero},
		"one repository": {two + "cacheVolumes: {maxSizePerRepository: »11GiB, maxSize: 10GiB}\n", one + "it is over maxSize, on line 13"},
		"one repository over what a silence says": {
			two + "cacheVolumes: {maxSizePerRepository: »151GiB}\n", one + "it is over maxSize, which is 150GiB when the file does not say it",
		},
	})
	for name, file := range map[string]string{
		"the least": small("1", "memory: 640MiB, pids: 384, jobTimeout: 1m") + "cacheVolumes: {maxSize: 10GiB, maxSizePerRepository: 10GiB}\n",
		"the most":  small("1", "memory: 2GiB, pids: 4194304, jobTimeout: 120h"),
	} {
		t.Run(name, func(t *testing.T) { accepted(t, judged{file: file}) })
	}
}
