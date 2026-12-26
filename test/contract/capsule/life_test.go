// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/helper"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// A workflow may give a service of its own a limit. The Docker inside can keep it only
// where the helper left it the controllers of the capsule's cgroup.
func TestAContainerOfAJobHasTheLimitsThatItNames(t *testing.T) {
	t.Parallel()
	job, files := images(t)
	c := start(t, job, with(t, files, runpools), nil)
	c.ready(t)
	c.idle(t)
	run := func(program []string, limits ...string) (string, error) {
		return docker("", slices.Concat([]string{"exec", c.name, "docker", "run", "--rm"}, limits, []string{idle, "/bin/busybox"}, program)...)
	}
	got, err := run([]string{"cat", "/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/cpu.max", "/sys/fs/cgroup/pids.max"},
		"--memory", "64m", "--cpus", "0.5", "--pids-limit", "50")
	if want := "67108864\n50000 100000\n50"; got != want || err != nil {
		t.Errorf("the kernel holds the container to %q, %v; want %q", got, err, want)
	}
	greedy := []string{"dd", "if=/dev/zero", "of=/dev/null", "bs=256M", "count=1"}
	if _, err := run(greedy); err != nil {
		t.Fatalf("256 MiB with no limit: %v", err)
	}
	if _, err := run(greedy, "--memory", "64m", "--memory-swap", "64m"); code(err) != 137 {
		t.Errorf("256 MiB in a limit of 64 MiB are to be killed, which gives 137: %v", err)
	}
}

func TestACapsuleThatGetsNoCredentialEnds(t *testing.T) {
	t.Parallel()
	job, files := images(t)
	c := start(t, job, with(t, files, runpools), func(o *protocol.Order) { o.Wait = 1 })
	c.ready(t) // Its input stays open from here on, and nobody writes to it.
	if got := c.ends(t); got != protocol.NoRunner {
		t.Errorf("it ended with %d, and its log is\n%s", got, c.log(t))
	}
	if log := c.log(t); !strings.Contains(log, "no credential came: it had 1s") {
		t.Errorf("its log does not say why:\n%s", log)
	}
}

// The image of an operator may have a daemon.json of its own. The Docker inside takes
// it, and what it refuses is named before any credential is asked for.
func TestTheDockerOfAJobTakesTheSettingsOfItsImage(t *testing.T) {
	t.Parallel()
	job, files := images(t)
	for name, test := range map[string]struct{ settings, refused string }{
		"that say what the helper could say": {settings: `{"hosts": ["unix://` + helper.Socket + `"], "data-root": "/var/lib/docker", "iptables": true}`},
		"that it does not know":              {settings: `{"no-such-setting": true}`, refused: "no-such-setting"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			given := with(t, files, runpools)
			settings := filepath.Join(t.TempDir(), "docker")
			if err := os.Mkdir(settings, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(settings, "daemon.json"), []byte(test.settings), 0o600); err != nil {
				t.Fatal(err)
			}
			c := create(t, job, given, nil)
			ask(t, "", "cp", settings, c.name+":/etc/")
			c.start(t)
			if test.refused == "" {
				c.ready(t)
				return
			}
			if word := c.says(t); word.Word != protocol.Failed || !strings.Contains(word.Why, test.refused) {
				t.Fatalf("it says %+v, and does not name %s", word, test.refused)
			}
			if got := c.ends(t); got != protocol.NoRunner {
				t.Errorf("it ended with %d, want %d", got, protocol.NoRunner)
			}
		})
	}
}

// The runner of this test has a listener and a worker by the names of GitHub's. As
// GitHub's does, its listener starts the worker without the credential.
const runner = `set -e
printf %s "$` + helper.CredentialName + `" | sha256sum
cp /bin/bash /tmp/` + protocol.ListenerName + `
cp /bin/sleep /tmp/` + helper.WorkerName + `
exec /tmp/` + protocol.ListenerName + ` -c 'env --unset=` + helper.CredentialName + ` /tmp/` + helper.WorkerName + ` 900 & wait'`

// processes gives the name, the command line and the environment of each process.
const processes = `cd /proc
for each in [0-9]*; do
  { name=$(cat $each/comm) && line=$(tr '\0' ' ' <$each/cmdline) && has=$(tr '\0' ' ' <$each/environ); } 2>/dev/null || continue
  printf '%s\t%s\t%s\n' "$name" "$line" "$has" | tr '\n' ' '
  echo
done`

func TestOnlyTheRunnerIsGivenItsCredential(t *testing.T) {
	t.Parallel()
	job, files := images(t)
	c := start(t, job, with(t, files, runpools), func(o *protocol.Order) { o.Runner = []string{"/bin/bash", "-c", runner} })
	c.ready(t)
	const secret = "the-one-word-that-only-a-runner-reads"
	if _, err := c.in.Write([]byte(secret + "\n")); err != nil {
		t.Fatal(err)
	}
	if word := c.says(t); word.Word != protocol.Busy {
		t.Fatalf("the capsule says %+v, and its log is\n%s", word, c.log(t))
	}
	sum := sha256.Sum256([]byte(secret))
	if log := c.log(t); !strings.Contains(log, hex.EncodeToString(sum[:])) || strings.Contains(log, secret) {
		t.Errorf("the runner was to get the credential, and the log not to have it:\n%s", log)
	}
	if strings.Contains(ask(t, "", "inspect", c.name), secret) {
		t.Error("Docker tells the credential of a capsule")
	}
	var seen []string
	for line := range strings.Lines(ask(t, processes, "exec", "--interactive", "--user", "0", c.name, "bash")) {
		each := strings.Split(line, "\t")
		if len(each) != 3 {
			t.Fatalf("a process is told as %q", line)
		}
		seen = append(seen, each[0])
		if strings.Contains(each[1], secret) {
			t.Errorf("the command line of %s has the credential", each[0])
		}
		if has := strings.Contains(each[2], secret); has != (each[0] == protocol.ListenerName) {
			t.Errorf("that the environment of %s has the credential is %t", each[0], has)
		}
	}
	for _, name := range []string{"helper", "dockerd", protocol.ListenerName, helper.WorkerName} {
		if !slices.Contains(seen, name) {
			t.Errorf("no process is %s: %q", name, seen)
		}
	}
	// The one file that has it is the one that says what is looked for, and shows that the
	// search finds it.
	const looks = `cat >/tmp/sought
shopt -s extglob dotglob
grep --recursive --fixed-strings --files-with-matches --devices=skip --no-messages --file=/tmp/sought /dev/shm /!(dev|proc|sys) || true`
	if found := ask(t, secret, "exec", "--interactive", "--user", "0", c.name, "bash", "-c", looks); found != "/tmp/sought" {
		t.Errorf("the credential lies in %q", found)
	}

	// A stop reaches the listener, and its end is that of the capsule.
	ask(t, "", "stop", "-t", "60", c.name)
	if got := c.ends(t); got != 143 {
		t.Errorf("a stop ended it with %d, want 143", got)
	}
}
