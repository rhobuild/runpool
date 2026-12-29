// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// TestATryNamesWhatAJobCannotDo, with the words of Docker, which has what a step of the job has. A client
// that left a program behind did what it was asked, and one whose Docker ended does not know that.
func TestATryNamesWhatAJobCannotDo(t *testing.T) {
	for fails, want := range map[string]string{
		"nothing":        saysReady,
		"leaves":         saysReady,
		"import":         `{"word":"failed","why":"a job cannot make an image: docker import: exit status 1: why it failed"}`,
		"network create": `{"word":"failed","why":"a job cannot make a network: docker network: exit status 1: why it failed"}`,
		"run --detach":   `{"word":"failed","why":"a job cannot start a container: docker run: exit status 1: why it failed"}`,
		"run --rm":       `{"word":"failed","why":"a job cannot use a container beside another: docker run: exit status 1: why it failed"}`,
		"build":          `{"word":"failed","why":"a job cannot build an image: docker build: exit status 1: why it failed"}`,
		"falls":          `{"word":"failed","why":"a job cannot make an image: Docker ended before it answered: signal: killed: `,
	} {
		t.Run(fails, func(t *testing.T) {
			l := newLife(t, "")
			l.order.Try, l.capsule.at.helper = true, put(t, l.order.Folder+"/helper", "", 0o755)
			l.gives("DOCKER_BUILDKIT=" + inValue)
			l.gives("BUILDX_BUILDER=made-by-a-job")
			l.gives("DOCKER_CONTENT_TRUST=1")
			others := l.capsule.at.run
			l.capsule.at.run = func(command *exec.Cmd) error {
				if filepath.Base(command.Path) != "docker" {
					return others(command)
				}
				l.start(command)
				if got := variable(command.Env, "DOCKER_BUILDKIT"); got != inValue {
					t.Errorf("docker is asked with the variable %q of the profile", got)
				}
				if builder, trust := variable(command.Env, "BUILDX_BUILDER"), variable(command.Env, "DOCKER_CONTENT_TRUST"); builder != "default" || trust != "0" {
					t.Errorf("it builds with %q, and asks for signed images with %q", builder, trust)
				}
				asks := strings.Join(command.Args[1:], " ")
				switch {
				case fails == "leaves":
					return exec.ErrWaitDelay
				case fails == "falls":
					l.dockerFalls()
				case !strings.HasPrefix(asks, fails):
					return nil
				case fails == "build" && !strings.Contains(asks, "--quiet"):
					fmt.Fprintln(command.Stderr, "#1 all that it did before")
				}
				fmt.Fprintln(command.Stderr, "why it failed")
				return errors.New("exit status 1")
			}
			l.run(t.Context())
			l.hears(want)
			_ = l.credential.Close()
			l.ends(protocol.NoRunner)
		})
	}
}

// TestATryThatHangsNamesItsStep: whoever waits for the capsule could say only that it was not ready.
func TestATryThatHangsNamesItsStep(t *testing.T) {
	_, _, o := image(t)
	hangs := place{helper: put(t, t.TempDir()+"/helper", "", 0o755), run: func(*exec.Cmd) error {
		<-time.After(2 * time.Hour)
		return errors.New("signal: killed")
	}}
	synctest.Test(t, func(t *testing.T) {
		ended := &daemon{done: make(chan struct{}), err: errors.New("exit status 1")}
		close(ended.done) // That is told only of a client that ends by itself.
		err := Capsule{at: hangs}.try(t.Context(), booted{order: o, docker: ended})
		if want := "a job cannot make an image: docker import: it had 3m0s, and it said nothing"; err == nil || err.Error() != want {
			t.Errorf("it says %v, and not %q", err, want)
		}
	})
}

// TestAContainerSaysWhatItLacks: Docker starts one all the same where it cannot give the limit. One that
// has its limit looks for the other container until its time is over, since that one may still be starting.
func TestAContainerSaysWhatItLacks(t *testing.T) {
	const nobody = "127.0.0.1:0" // No program can have that port.
	const alone = "it does not reach the container service in 30s: dial tcp " + nobody
	for name, test := range map[string]struct{ group, at, limit, why string }{
		"another container":                {"0::/\n", "", "67108864\n", alone},
		"another, and sees all the groups": {"0::/docker/one\n", "docker/one", "67108864\n", alone},
		"its limit":                        {"0::/\n", "", "max\n", `a container that was given 67108864 bytes of memory at most has the limit "max"`},
	} {
		root := t.TempDir()
		put(t, filepath.Join(root, "proc/self/cgroup"), test.group, 0o644)
		put(t, filepath.Join(root, "sys/fs/cgroup", test.at, "memory.max"), test.limit, 0o644)
		synctest.Test(t, func(t *testing.T) {
			var said strings.Builder
			if code := client(&said, root, nobody).Run(t.Context()); code != 1 || !strings.HasPrefix(said.String(), test.why) {
				t.Errorf("%s: it ends with %d and says %q", name, code, &said)
			}
		})
	}
}
