// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

// engined plants a tree whose Dockerfiles build what they have to, on a computer
// with an engine, but for some files. One with the text of a dash is not there.
func engined(t *testing.T, but map[string]string) *tree {
	t.Helper()
	files := map[string]string{
		"build/controller/Dockerfile":                      "FROM example.test/base:1@sha256:aa\n",
		"build/capsule/Dockerfile":                         "FROM example.test/runner:1@sha256:bb\n",
		"cmd/a.go":                                         "",
		host + "platform":                                  "linux/arm64",
		host + "controller/usr/local/bin/runpool":          ofTheBuild,
		host + "controller/etc/motd/10-uname":              "#!/bin/sh\nuname\n",
		host + "controller/etc/empty":                      "",
		host + "capsule/usr/local/bin/capsule-supervisor":  ofTheBuild,
		host + "capsule/bin/sh":                            "\x7fELF a shell",
		host + "capsule/usr/local/bin/docker-init/tini-of": "\x7fELF another",
	}
	maps.Copy(files, but)
	maps.DeleteFunc(files, func(_, text string) bool { return text == "-" })
	planted := plant(t, files)
	bin := t.TempDir()
	for _, name := range []string{"go", "git", "docker"} {
		if err := standAs(filepath.Join(bin, name), ""); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("GORACE", "atexit_sleep_ms=0") // with the race detector a program waits a second to end
	t.Setenv("DOCKER_DEFAULT_PLATFORM", "linux/s390x")
	return planted
}

// containers gives those that are there.
func containers(t *testing.T, planted *tree) []string {
	t.Helper()
	found, err := filepath.Glob(planted.path(host + "containers/*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestAnImageIsJudgedByWhatItHolds(t *testing.T) {
	const controller, capsule = "build/controller/Dockerfile", "build/capsule/Dockerfile"
	for _, test := range []struct {
		name string
		but  map[string]string
		want []string // the problems, or what is left
		err  string   // the first line of why it could not judge
		code code
	}{
		{name: "both are what they have to be", code: holds},
		{name: "Git wrote the lines as Windows ends them", but: map[string]string{controller: "FROM example.test/base:1@sha256:aa\r\n"}, code: holds},
		{name: "a shell is in the one of the controller", but: map[string]string{host + "controller/bin/sh": "\x7fELF a shell"},
			want: []string{controller + ": the image has a program beside its own: /bin/sh"}, code: broken},
		{name: "the controller is another one", but: map[string]string{host + "controller/usr/local/bin/runpool": "\x7fELF an older one"},
			want: []string{controller + ": /usr/local/bin/runpool of the image is not the program that was compiled"}, code: broken},
		{name: "there is no controller", but: map[string]string{host + "controller/usr/local/bin/runpool": "-"},
			want: []string{controller + ": the image has no /usr/local/bin/runpool"}, code: broken},
		{name: "the controller does not start", but: map[string]string{host + "controller.ends": "127"},
			want: []string{controller + ": the image does not start: version --json ended with 127"}, code: broken},
		{name: "Docker starts no controller", but: map[string]string{host + "controller.ends": "125"},
			err: "docker run ended with 125: it ends <nil>", code: stopped},
		{name: "the supervisor is another one", but: map[string]string{host + "capsule/usr/local/bin/capsule-supervisor": "\x7fELF an older one"},
			want: []string{capsule + ": /usr/local/bin/capsule-supervisor of the image is not the program that was compiled"}, code: broken},
		{name: "there is no supervisor", but: map[string]string{host + "capsule/usr/local/bin/capsule-supervisor": "-"},
			want: []string{capsule + ": the image has no /usr/local/bin/capsule-supervisor"}, code: broken},
		{name: "the capsule cannot say what it holds", but: map[string]string{host + "capsule.ends": "127"},
			err: "cat in the image of " + capsule + " ended with 127: it ends <nil>", code: stopped},
		{name: "a rule refuses a line", but: map[string]string{
			host + "controller/bin/sh": "\x7fELF a shell",
			host + "controller.advice": `{"warnings": [{"ruleName": "Casing", "detail": "wrong", "url": "https://example.test", "location": {"ranges": [{"start": {"line": 3}}]}}]}`},
			want: []string{controller + ":3: wrong (Casing)", controller + ": the image has a program beside its own: /bin/sh"}, code: broken},
		{name: "a line is no order", but: map[string]string{
			host + "capsule.advice": `{"warnings": null, "buildError": {"message": "unknown instruction: COPPY", "location": {"ranges": [{"start": {"line": 2}}]}}}`,
			host + "capsule.fails":  "it was built"},
			want: []string{capsule + ":2: unknown instruction: COPPY"}, code: broken},
		{name: "a rule refuses the whole of one", but: map[string]string{
			host + "capsule.advice": `{"warnings": [{"ruleName": "Whole", "detail": "wrong", "location": {}}]}`},
			want: []string{capsule + ": wrong (Whole)"}, code: broken},
		{name: "Docker refuses and does not say what", but: map[string]string{host + "controller.advice": `{"warnings": null}`},
			err: "docker build --call check of " + controller + ` ended with 1: {"warnings": null}`, code: stopped},
		{name: "Docker knows no such call", but: map[string]string{host + "controller.advice": "unknown flag: --call"},
			err: "docker build --call check of " + controller + " ended with 1: unknown flag: --call", code: stopped},
		{name: "one is not built", but: map[string]string{host + "capsule.fails": "the network is down"},
			err: "docker build --quiet --file " + capsule + " --tag runpool-check:capsule --output type=docker . ended with 1: the network is down", code: stopped},
		{name: "a rule refuses a line of one that is not built", but: map[string]string{
			host + "capsule.advice": `{"warnings": [{"ruleName": "Casing", "detail": "wrong", "location": {"ranges": [{"start": {"line": 3}}]}}]}`,
			host + "capsule.fails":  "the network is down"},
			want: []string{capsule + ":3: wrong (Casing)"},
			err:  "docker build --quiet --file " + capsule + " --tag runpool-check:capsule --output type=docker . ended with 1: the network is down", code: broken},
		{name: "one has no base", but: map[string]string{controller: "COPY a b\n"}, err: controller + " names no base", code: stopped},
		{name: "the programs do not compile", but: map[string]string{host + "go.fails": "cmd/a.go:3:1: undefined: x"},
			want: []string{"cmd/a.go:3: undefined: x"}, code: broken},
		{name: "the programs are not built and no place is named", but: map[string]string{host + "go.fails": "error obtaining VCS status"},
			err: "the build failed: error obtaining VCS status", code: stopped},
		{name: "no engine answers", but: map[string]string{host + "platform": "-"},
			want: []string{"the images, since no engine of Docker answers: no daemon"}, code: partial},
		{name: "the engine is of another system", but: map[string]string{host + "platform": "windows/amd64"},
			want: []string{"the images, since the engine of Docker is of windows/amd64 and they are of Linux"}, code: partial},
	} {
		t.Run(test.name, func(t *testing.T) {
			planted := engined(t, test.but)
			v := judgeImages(t.Context(), planted, asked{})
			same(t, slices.Concat(shown(v.problems), v.left), test.want...)
			if first, _, _ := strings.Cut(fmt.Sprint(v.err), "\n"); first != test.err && (v.err != nil || test.err != "") {
				t.Errorf("it could not judge: %v", v.err)
			}
			if v.code() != test.code || test.code == holds && v.read != 2 {
				t.Errorf("it judged %d images and ended with %d, want %d", v.read, v.code(), test.code)
			}
			if left := containers(t, planted); left != nil {
				t.Errorf("it left %v", left)
			}
		})
	}
}

// With no Docker the call says why it judged nothing, and never that the tree holds.
func TestWithNoDockerNoImageIsJudged(t *testing.T) {
	planted := engined(t, nil)
	t.Setenv("PATH", t.TempDir())
	v := judgeImages(t.Context(), planted, asked{})
	same(t, v.left, "the images, since this computer has no docker")
	if v.code() != partial {
		t.Errorf("it ended with %d: %v", v.code(), v.err)
	}
}

// The registry answers late, and what is built is built once.
func TestABaseIsBroughtBeforeItsBuild(t *testing.T) {
	planted := engined(t, map[string]string{host + "down": "xx"})
	synctest.Test(t, func(t *testing.T) {
		if v := judgeImages(t.Context(), planted, asked{}); v.code() != holds {
			t.Errorf("it ended with %d: %v %v", v.code(), shown(v.problems), v.err)
		}
	})
	calls, err := os.ReadFile(planted.path(host + "calls"))
	if err != nil {
		t.Fatal(err)
	}
	// The first build of each image is the one that builds nothing.
	const want = "version pull pull pull build build run pull build build run"
	if got := strings.Join(strings.Fields(string(calls)), " "); got != want {
		t.Errorf("it asked Docker for\n\t%s\nwant\n\t%s", got, want)
	}
}

// What a compiler says is told once by all the checks that compile, and without the
// words that go run adds.
func TestWhatTheCompilerRefusesIsOfItsPlace(t *testing.T) {
	planted := engined(t, map[string]string{host + "go.fails": "# example.test/cmd\ncmd/a.go:3:1: undefined: x\nbuild: linux/arm64: exit status 1\n"})
	_, wrong, err := planted.compile(t.Context(), "linux/arm64")
	if want := []problem{{path: "cmd/a.go", line: 3, what: "undefined: x", compile: true}}; err != nil || !reflect.DeepEqual(wrong, want) {
		t.Errorf("got %+v and %v; want %+v", wrong, err, want)
	}
}

// The end of docker run, which a call that is cut kills, is not the end of what runs
// in the container, and one that was made and has not begun stays too.
func TestACutCallLeavesNoContainer(t *testing.T) {
	for _, state := range []string{"created", "running"} {
		t.Run(state, func(t *testing.T) { cutWhile(t, state) })
	}
}

func cutWhile(t *testing.T, state string) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	planted := engined(t, map[string]string{host + "controller." + state: listener.Addr().String()})
	ctx, cut := context.WithCancelCause(t.Context())
	defer cut(nil)
	ended := make(chan verdict, 1)
	go func() {
		defer listener.Close() // nothing hangs any more
		ended <- judgeImages(ctx, planted, asked{})
	}()
	hangs, err := listener.Accept()
	if err != nil {
		t.Fatalf("no container began: %v", (<-ended).err)
	}
	defer hangs.Close()
	if got := containers(t, planted); len(got) != 1 {
		t.Errorf("before the cut there are %v", got)
	}
	cut(errors.New("somebody ended it"))
	if v := <-ended; v.code() != stopped || v.err.Error() != "somebody ended it while docker ran" {
		t.Errorf("it ended with %d: %v", v.code(), v.err)
	}
	if left := containers(t, planted); left != nil {
		t.Errorf("it left %v", left)
	}
}

// An image that a release publishes and that is not in the list would be judged by
// nobody.
func TestEachImageOfTheTreeIsJudged(t *testing.T) {
	files, err := filepath.Glob("../../build/*/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	var want, got []string
	for _, file := range files {
		want = append(want, filepath.Base(filepath.Dir(file)))
	}
	for _, one := range images {
		got = append(got, one.name)
	}
	slices.Sort(got)
	same(t, got, want...)
}
