// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// marked is a credential that is looked for wherever it must not be. It opens
// nothing.
const marked = "a-marked-credential-of-this-test"

func TestTheCredentialIsOneWholeLine(t *testing.T) {
	for _, test := range []struct{ name, input, want string }{
		{"a line of Windows", marked + "\r\n", marked},
		{"a line with no end", marked, ""},
		{"an empty line", "\n" + marked + "\n", ""},
		{"the longest line", strings.Repeat("x", 64<<10-1) + "\n", strings.Repeat("x", 64<<10-1)},
		{"a line that is too long", marked + strings.Repeat("x", 64<<10) + "\n", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := credential(t.Context(), strings.NewReader(test.input), time.Hour, nil)
			if got != test.want || (err == nil) != (test.want != "") {
				t.Errorf("%d bytes, %v", len(got), err)
			}
			if err != nil && strings.Contains(err.Error(), marked) {
				t.Errorf("the error tells the credential: %v", err)
			}
		})
	}
}

// theImage is GitHub's own, and theRunner is its user.
var (
	theImage = protocol.Order{
		Folder: "/home/runner", Runner: []string{"/home/runner/run.sh", "--once"}, Listener: "/home/runner/bin/Runner.Listener",
		Variables: []string{"PATH=/of/the/image", "ACTIONS_RUNNER_PRINT_LOG_TO_STDOUT=1", "RUNNER_MANUALLY_TRAP_SIG=", "OF_THE_IMAGE=1"},
	}
	theRunner = identity{name: "runner", home: "/home/runner", user: 1001, group: 1001, groups: []uint32{1001, 123}}
)

// dockersOwn is the PATH of a container whose image has none, as Docker gives it.
const dockersOwn = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// TestTheRunnerWorksAsTheImageSays, when it does a job and when it is asked for
// its version: by the user of the image and in its folder.
func TestTheRunnerWorksAsTheImageSays(t *testing.T) {
	o := theImage
	o.Variables = []string{"OF_THE_IMAGE=1"}
	job, version := runner(o, theRunner, marked, io.Discard), versionCommand(t.Context(), o, theRunner, io.Discard)
	for name, got := range map[string]*exec.Cmd{"for a job": job, "for its version": version} {
		if want := (&syscall.Credential{Uid: 1001, Gid: 1001, Groups: []uint32{1001, 123}}); got.SysProcAttr == nil || !reflect.DeepEqual(got.SysProcAttr.Credential, want) {
			t.Errorf("%s it is another user than %+v", name, want)
		}
		if got.Dir != o.Folder {
			t.Errorf("%s it works in %q", name, got.Dir)
		}
		for one, want := range map[string]string{
			"PATH": dockersOwn, "HOME": "/home/runner", "USER": "runner", "LOGNAME": "runner", "OF_THE_IMAGE": "1",
		} {
			if given := variable(got.Env, one); given != want {
				t.Errorf("%s its %s is %q, and not %q", name, one, given, want)
			}
		}
	}
	if want := []string{o.Listener, "--version"}; !slices.Equal(version.Args, want) {
		t.Errorf("its version is asked by %q, and not %q", version.Args, want)
	}
	if version.WaitDelay == 0 {
		t.Error("a program that the runner left holds the question of its version for ever")
	}
}

// TestTheVersionOfTheRunnerIsRead, also after a log, which GitHub's runner writes when the
// file .env of its folder asks for it. With no version, the error has what was said.
func TestTheVersionOfTheRunnerIsRead(t *testing.T) {
	for _, test := range []struct {
		name, said string
		ended      error
		want, why  string
	}{
		{"alone", "2.339.1\r\n", nil, "2.339.1", ""},
		{"among its log", strings.Repeat("a line of its log\n", 500) + "[INFO Listener] Version: 2.1.0\n2.339.1\n[INFO Listener] end\n", nil, "2.339.1", ""},
		{"only inside its log", "[INFO Listener] Version: 2.339.1\n", nil, "", `it says none: "[INFO Listener] Version: 2.339.1"`},
		{"and it leaves a program", "2.339.1\n", exec.ErrWaitDelay, "2.339.1", ""},
		{"and it does not start", "2.339.1\nProcess terminated.\n No ICU package.\n", errors.New("exit status 134"), "", `exit status 134: "2.339.1 Process terminated. No ICU package."`},
	} {
		got, err := ask(t.Context(), time.Hour, func(_ context.Context, said io.Writer) error {
			_, err := io.WriteString(said, test.said)
			return cmp.Or(err, test.ended)
		})
		if got != test.want || (err == nil) != (test.why == "") || err != nil && err.Error() != "the version of the runner: "+test.why {
			t.Errorf("%s: %q, %v", test.name, got, err)
		}
	}
}

// theVersion is what the runner says when it is asked for its version.
const theVersion = "2.339.1"

// runOnce is the program that GitHub's runner is started by. It says its variables, but for
// its credential, and then does its act.
func runOnce(act string) int {
	if err := os.Unsetenv(CredentialName); err != nil {
		panic(err)
	}
	fmt.Fprintf(os.Stderr, "%q\n", os.Environ())
	return work(act)
}
