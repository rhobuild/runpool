// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestAJobKeepsWhatIsNotTheOperators: the variables and the places of a job that the
// runner, Docker or Runpool fill.
func TestAJobKeepsWhatIsNotTheOperators(t *testing.T) {
	const (
		aName    = "the name of a variable has letters from A to Z, digits and _, and begins with no digit"
		ofRunner = "GitHub's runner takes its own options from the variables that begin with ACTIONS_RUNNER_INPUT_"
		ofGitHub = "the variables that begin with GITHUB_ are those that GitHub gives to a job"
		ofUs     = "the variables that begin with RUNPOOL_ are of Runpool itself"
		ofDocker = "it says where Docker is and how to reach it, and each job has a Docker of its own at the usual place"
		tooLong  = "with its name it has more than 128 KiB, and Linux starts no program with it"
		aPath    = "it has to be the whole path of a file, which begins with / and has no // and no . or .. in it"
		aFile    = "it has to be a name in the folder files, or a path from there on, with no / at its ends and no // , . or .. in it"
		ofJobs   = "the variables that begin with RUNNER_ are given to a job by GitHub's runner, or to the runner by Runpool, but for RUNNER_TOOL_CACHE"
		longPath = "it has more than 4095 bytes, and Linux takes no longer path"
		longName = "a name in it has more than 255 bytes, and Linux takes no longer one"
		ofRun    = "/run is filled by Linux, Docker or Runpool, and no file goes there"
	)
	deep := func(bytes int) string {
		return strings.Repeat("/"+strings.Repeat("a", 254), 16) + "/" + strings.Repeat("a", bytes-16*255-1)
	}
	env := func(pairs string) string { return changed(t, "memory: 2GiB}", "memory: 2GiB, env: {"+pairs+"}}") }
	files := func(pairs string) string { return changed(t, "memory: 2GiB}", "memory: 2GiB, files: {"+pairs+"}}") }
	every := func(field, pairs string) string { return "everyProfile: {" + field + ": {" + pairs + "}}\n" }
	cases := map[string]judged{
		"a variable of every profile": {two + every("env", "»GITHUB_TOKEN: a"), "everyProfile.env.?: " + ofGitHub},
		"a variable that is too long": {env("A: »" + strings.Repeat("a", 128<<10-2)), "profiles[0].env.?: " + tooLong},
		"a PATH that is too long for the Docker of a job": {
			env("PATH: »" + strings.Repeat("/", 128<<10-len("PATH=/runpool/bin:"))), "profiles[0].env.?: with its name, and with /runpool/bin before it for Docker, it has more than 128 KiB, and Linux starts no program with it",
		},
		"a file of every profile": {two + every("files", "»/etc/hosts: a"), "everyProfile.files.?: /etc/hosts is filled by Linux, Docker or Runpool, and no file goes there"},
		"a file inside another": {
			files("/opt/a: a, »/opt/a/b/c: c"), "profiles[0].files.?: line 5 puts a file at a folder of this place",
		},
		"a file inside two of every profile, and again in a profile": {
			files("/opt/a/b/c: c, »/opt/a/b/c/d: d") + every("files", "/opt/a: a, »/opt/a/b/c: c"),
			"profiles[0].files.?: line 5 puts a file at a folder of this place\neveryProfile.files.?: line 13 puts a file at a folder of this place",
		},
		"a file inside one of its own that every profile has too": {
			files("/opt/a: b, »/opt/a/b: b") + every("files", "/opt/a: a"), "profiles[0].files.?: line 5 puts a file at a folder of this place",
		},
		"a file inside one of its own, when every profile has the first": {
			files("»/opt/a/b: b, /opt/a: a") + every("files", "/opt/a/b: c"), "profiles[0].files.?: line 5 puts a file at a folder of this place",
		},
		"a file around two that every profile has": {
			files("»/opt/a: a") + "everyProfile:\n  files:\n    /opt/a/b: b\n    /opt/a/c: c\n",
			"profiles[0].files.?: line 15 puts a file inside this place, which would have to be a folder",
		},
		"a file around one that every profile has, and that the profile has again": {
			files("/opt/a: a") + "everyProfile: {files: {/opt/a: a, »/opt/a/b: b}}\n", "everyProfile.files.?: line 13 puts a file at a folder of this place",
		},
		"a file inside a place that is refused": {
			files("»/run/a: a, »/run/a/b: b, »/run/c: »c/"),
			"profiles[0].files.?: " + ofRun + "\nprofiles[0].files.?: " + ofRun + "\nprofiles[0].files.?: " + ofRun + "\nprofiles[0].files.?: " + aFile,
		},
		"a place that is too long":             {files("»" + deep(4096) + ": a"), "profiles[0].files.?: " + longPath},
		"a place with a name that is too long": {files("»/opt/" + strings.Repeat("a", 256) + "/b: a"), "profiles[0].files.?: " + longName},
		"a name that is too long":              {files("/opt/a: »" + strings.Repeat("a", 256)), "profiles[0].files.?: " + longName},
		"a name with a space after it":         {files("/opt/a: »'a '"), "profiles[0].files.?: it begins or ends with a space"},
		"a variable that the document refuses": {
			env("»'A\u200b': a"), "profiles[0].env.?: a line break, a tab, a space of another kind or a character that nobody sees stands in it",
		},
		"a file inside another of every profile": {
			two + every("files", "»/opt/a/b: b, /opt/a: a"), "everyProfile.files.?: line 13 puts a file at a folder of this place",
		},
		"a file inside one that every profile has": {
			files("»/opt/a/b: b") + every("files", "/opt/a: a"), "profiles[0].files.?: line 13 puts a file at a folder of this place",
		},
		"a file around one that every profile has": {
			files("»/opt/a: a") + every("files", "/opt/a/b: b"), "profiles[0].files.?: line 13 puts a file inside this place, which would have to be a folder",
		},
	}
	for name, told := range map[string]string{
		"'A B'": aName, "9A": aName, "A-B": aName, "Ñ": aName, "actions_runner_input_jitconfig": ofRunner, "ACTIONS_RUNNER_INPUT_URL": ofRunner,
		"GitHub_Token": ofGitHub, "GITHUB_ACTIONS": ofGitHub, "RUNPOOL_CACHE": ofUs, "runpool_x": ofUs,
		"RUNNER_NAME": ofJobs, "runner_allow_runasroot": ofJobs, "runner_tool_cache": ofJobs, "RUNNER_TOOL_CACHES": ofJobs,
		"DOCKER_HOST": ofDocker, "docker_context": ofDocker, "DOCKER_CERT_PATH": ofDocker, "DOCKER_TLS": ofDocker, "DOCKER_TLS_VERIFY": ofDocker,
	} {
		cases["the variable "+name] = judged{env("»" + name + ": a"), "profiles[0].env.?: " + told}
	}
	for place, told := range map[string]string{
		"opt/a": aPath, "/opt//a": aPath, "/opt/../a": aPath, "/opt/a/": aPath, "/": aPath, "'/opt/a '": "it begins or ends with a space",
		"/etc/docker/daemon.json/..": aPath,
	} {
		cases["the place "+place] = judged{files("»" + place + ": a"), "profiles[0].files.?: " + told}
	}
	for closed, below := range map[string]string{
		"/proc": "/1/environ", "/sys": "/fs", "/dev": "/null", "/run": "/docker.sock", "/var/run": "/docker.sock", "/var/lock": "/a",
		"/runpool": "/helper", "/cache": "/a", "/var/lib/docker": "/a",
		"/.dockerenv": "", "/etc/resolv.conf": "", "/etc/hosts": "", "/etc/hostname": "", "/etc/mtab": "",
	} {
		cases["the place "+closed+below] = judged{
			files("»" + closed + below + ": a"), "profiles[0].files.?: " + closed + " is filled by Linux, Docker or Runpool, and no file goes there",
		}
	}
	for _, place := range []string{"/etc/passwd", "/etc/group", "/etc/passwd/a"} {
		cases["the place "+place] = judged{
			files("»" + place + ": a"), "profiles[0].files.?: " + strings.TrimSuffix(place, "/a") +
				" says who the users of the image are, and a job runs as the one that the image names there: change it in the image",
		}
	}
	for folder, inside := range map[string]string{"/var": "/var/run", "/var/lib": "/var/lib/docker", "/etc": "/etc/resolv.conf"} {
		cases["the folder "+folder] = judged{files("»" + folder + ": a"), "profiles[0].files.?: it is a folder, since " + inside + " is in it"}
	}
	for _, name := range []string{"/a", "../a", "a/../../b", "a//b", "a/", ".", "./a"} {
		cases["the name "+name] = judged{files("/opt/a: »" + name), "profiles[0].files.?: " + aFile}
	}
	refusals(t, cases)
	for name, file := range map[string]string{
		"variables": env("http_proxy: a, HTTP_PROXY: b, _A9: '', RUNNER_TOOL_CACHE: /opt/tools, DOCKER_CONFIG: /opt/docker, DOCKER_BUILDKIT: 1, " +
			"DOCKER_HOSTS: a, GITHUB: a, ACTIONS_RUNNER_PRINT_LOG_TO_STDOUT: 0, ACTIONS_RUNNER_HOOK_JOB_STARTED: /opt/a, ACTIONS_RUNNER_HOOK_JOB_COMPLETED: /opt/a"),
		"the longest variable":       env("A: " + strings.Repeat("a", 128<<10-3)),
		"the longest PATH":           env("PATH: " + strings.Repeat("/", 128<<10-len("PATH=/runpool/bin:")-1)),
		"files":                      files("/opt/a: a, /opt/ab: a, /opt/a.d/b: c/d, /etc/hosts.allow: e, /runner/a: a, /var/lib/dockerfile: a, /devices: a"),
		"the longest place and name": files(deep(4095) + ": " + strings.Repeat("a", 255)),
		"the place of every profile": files("/opt/a: b") + every("files", "/opt/a: a"),
	} {
		t.Run(name, func(t *testing.T) { accepted(t, judged{file: file}) })
	}
}

// TestALargeFileIsReadInAMoment: what every profile has is judged once. Judged again
// for each, a file that is within the limits of its size would take minutes.
func TestALargeFileIsReadInAMoment(t *testing.T) {
	var file strings.Builder
	file.WriteString("everyProfile:\n  files:\n")
	for i := range 25 {
		fmt.Fprintf(&file, "    /%d%s: a\n", i, strings.Repeat("/a", 2000))
	}
	file.WriteString("profiles:\n")
	var names []string
	for i := range 2000 {
		names = append(names, fmt.Sprintf("p%d", i))
		fmt.Fprintf(&file, "  - {name: p%d, cpu: 1, memory: 2GiB, files: {/opt/a: a}}\n", i)
	}
	whole := edited(t, two, "profiles:\n  - {name: small, cpu: 1, memory: 2GiB}\n  - {name: large, cpu: 2, memory: 4GiB}\n", file.String(),
		"[small]", "["+strings.Join(names, ", ")+"]", "[large]", "[p0]")
	began := time.Now()
	accepted(t, judged{file: whole})
	if took := time.Since(began); took > 10*time.Second { // It takes a small part of one.
		t.Errorf("a file of %d KiB is read in %v", len(whole)>>10, took)
	}
}

// TestAnImageSaysWhichItIs, and what is said of it does not have its name.
func TestAnImageSaysWhichItIs(t *testing.T) {
	const (
		aName  = "it has to be the name of an image with its tag or its digest, as in ghcr.io/owner/name:1.0"
		noTag  = "it has no tag and no digest, and whoever takes it for latest does not say so: write the one that it is"
		anID   = "it is the ID of an image on one machine, and no registry knows it: write its name with its tag or its digest"
		sha256 = "its digest has to be sha256: and 64 digits from 0 to f"
	)
	digest := "sha256:" + strings.Repeat("a1", 32)
	image := func(name string) string { return changed(t, "memory: 2GiB}", "memory: 2GiB, image: "+name+"}") }
	refusals(t, map[string]judged{
		"no tag":                  {image("»ghcr.io/example-company/ci"), "profiles[0].image: " + noTag},
		"no name":                 {image("»'https://ghcr.io/example-company/ci:1'"), "profiles[0].image: " + aName},
		"capitals":                {image("»example/CI:1"), "profiles[0].image: " + aName},
		"an ID":                   {image("»" + digest), "profiles[0].image: " + anID},
		"an ID that is cut short": {image("»sha256:0123456789ab"), "profiles[0].image: " + anID},
		"an ID by itself":         {image("»" + strings.TrimPrefix(digest, "sha256:")), "profiles[0].image: " + aName},
		"a short digest":          {image("»example/ci@sha256:a1"), "profiles[0].image: " + sha256},
		"two digests":             {image("»example/ci@" + digest + "@" + digest), "profiles[0].image: " + sha256},
		"another digest":          {image("»example/ci@sha512:" + strings.Repeat("a1", 64)), "profiles[0].image: " + sha256},
	})
	for _, name := range []string{"example/ci:latest", "ci:1", "example/ci@" + digest, "localhost:5000/ci:1@" + digest, "example/sha256:1"} {
		accepted(t, judged{file: image(name)})
	}
}

// TestANetworkIsOpenedOnceAndNotAgainstADenial.
func TestANetworkIsOpenedOnceAndNotAgainstADenial(t *testing.T) {
	allow := func(ranges string) string {
		return changed(t, "memory: 2GiB}", "memory: 2GiB, allowPrivateCIDRs: ["+ranges+"]}")
	}
	const denied, every = "network:\n  denyCIDRs:\n    - 10.9.0.0/16\n    - 10.0.0.0/16\n", "everyProfile: {allowPrivateCIDRs: [10.0.8.20/31]}\n"
	refusals(t, map[string]judged{
		"inside a denied range": {
			allow("10.1.0.0/24, »10.0.8.0/24") + denied, "profiles[0].allowPrivateCIDRs[1]: 10.0.8.0/24 cannot be allowed: 10.0.0.0/16 is denied, and that wins (line 16)",
		},
		"the denied range itself": {
			allow("»10.0.0.0/16") + denied, "profiles[0].allowPrivateCIDRs[0]: 10.0.0.0/16 cannot be allowed: 10.0.0.0/16 is denied, and that wins (line 16)",
		},
		"for every profile, once": {
			two + strings.Replace(every, "[", "[»", 1) + denied,
			"everyProfile.allowPrivateCIDRs[0]: 10.0.8.20/31 cannot be allowed: 10.0.0.0/16 is denied, and that wins (line 17)",
		},
		"more than anybody means": {
			allow("»8.0.0.0/6"), "profiles[0].allowPrivateCIDRs[0]: 8.0.0.0/6 cannot be allowed: it would open the whole of 10.0.0.0/8 with it",
		},
		"another version of IP": {
			allow("»'fd00::/8'"), "profiles[0].allowPrivateCIDRs[0]: fd00::/8 is no range of IPv4, and a job has no other",
		},
		"more than anybody means, and denied": {
			allow("»8.0.0.0/6") + "network: {denyCIDRs: [8.0.0.0/5]}\n", "profiles[0].allowPrivateCIDRs[0]: 8.0.0.0/6 cannot be allowed: it would open the whole of 10.0.0.0/8 with it",
		},
		"inside two denied ranges": {
			allow("»10.0.8.0/24") + denied + "    - 10.0.0.0/8\n", "profiles[0].allowPrivateCIDRs[0]: 10.0.8.0/24 cannot be allowed: 10.0.0.0/8 is denied, and that wins (line 17)",
		},
		"inside a half of all addresses": {
			allow("»10.0.8.0/24") + "network: {denyCIDRs: [0.0.0.0/1]}\n", "profiles[0].allowPrivateCIDRs[0]: 10.0.8.0/24 cannot be allowed: 0.0.0.0/1 is denied, and that wins (line 13)",
		},
		"twice in a profile":        {allow("10.0.5.10/32, »10.0.5.10/32"), "profiles[0].allowPrivateCIDRs[1]: line 5 has it already"},
		"in a profile and in every": {allow("»10.0.8.20/31") + every, "profiles[0].allowPrivateCIDRs[0]: line 13 has it already"},
		"twice in every":            {two + "everyProfile: {allowPrivateCIDRs: [10.0.8.20/31, »10.0.8.20/31]}\n", "everyProfile.allowPrivateCIDRs[1]: line 13 has it already"},
		"three times in a profile": {
			changed(t, "  - {name: small, cpu: 1, memory: 2GiB}\n",
				"  - name: small\n    cpu: 1\n    memory: 2GiB\n    allowPrivateCIDRs:\n      - 10.0.5.10/32\n      - »10.0.5.10/32\n      - »10.0.5.10/32\n"),
			"profiles[0].allowPrivateCIDRs[1]: line 9 has it already\nprofiles[0].allowPrivateCIDRs[2]: line 9 has it already",
		},
		"denied twice": {two + "network: {denyCIDRs: [10.9.0.0/16, »10.9.0.0/16]}\n", "network.denyCIDRs[1]: line 13 has it already"},
	})
	t.Run("a denied part, and every private range", func(t *testing.T) {
		accepted(t, judged{file: allow("10.0.0.0/8, 10.1.0.0/16") + "network: {denyCIDRs: [10.9.0.0/16], unsafePrivateNetworks: true}\n"})
	})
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
		"a short life":   {small("1", "memory: 2GiB, jobTimeout: »59s"), "profiles[0].jobTimeout: " + life},
		"a long life":    {small("1", "memory: 2GiB, jobTimeout: »120h1s"), "profiles[0].jobTimeout: " + life},
		"one repository": {two + "cacheVolumes:\n  maxSizePerRepository: »11GiB\n  maxSize: 10GiB\n", one + "it is over maxSize, on line 15"},
		"one repository, beside a name that there is not": {
			two + "cacheVolumes: {»unused: 1h, maxSize: 10GiB, maxSizePerRepository: »11GiB}\n",
			"cacheVolumes.?: there is no such field here, and there are maxSize, maxSizePerRepository, unusedFor\n" + one + "it is over maxSize, on line 13",
		},
		"one repository over what a silence says": {
			two + "cacheVolumes: {maxSizePerRepository: »151GiB}\n", one + "it is over maxSize, which is 150GiB when the file does not say it",
		},
		"all under what a silence says": {
			two + "cacheVolumes: {maxSize: »14GiB}\n", all + "it is under maxSizePerRepository, which is 15GiB when the file does not say it",
		},
	})
	for name, file := range map[string]string{
		"the least":            small("1", "memory: 640MiB, pids: 384, jobTimeout: 1m"),
		"the most":             small("1", "memory: 2GiB, pids: 4194304, jobTimeout: 120h"),
		"volumes of one":       two + "cacheVolumes: {maxSize: 10GiB, maxSizePerRepository: 10GiB}\n",
		"volumes of a default": two + "cacheVolumes: {maxSize: 15GiB}\n",
	} {
		t.Run(name, func(t *testing.T) { accepted(t, judged{file: file}) })
	}
}
