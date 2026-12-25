// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/check/faults"
)

const (
	// faultsLimit is that of the whole list, with its build. It is under the
	// limit of the call, as that of the tests is.
	faultsLimit = 4 * time.Minute
	// faultLimit ends one test. A test that waits for ever does not refuse a
	// fault: it would take this long each time, and say nothing of it.
	faultLimit = 20 * time.Second
)

// judgeFaults plants each fault of the list and runs the one test that has to
// refuse it.
func judgeFaults(ctx context.Context, t *tree, _ asked) verdict {
	ctx, cancel := context.WithTimeoutCause(ctx, faultsLimit, fmt.Errorf("the limit of %s ended", faultsLimit))
	defer cancel()
	v := refused(ctx, t, faults.List, faultLimit)
	if len(faults.Engine) > 0 {
		v.waits = append(v.waits, fmt.Sprintf("%d faults, which need a Docker host", len(faults.Engine)))
	}
	return v
}

// refused builds each package once, with all of its faults, and then runs each
// test alone, as many at a time as there are processors. The flags are those of
// the tests, so that the two share what neither changes.
func refused(ctx context.Context, t *tree, list []faults.Fault, limit time.Duration) verdict {
	v := verdict{unit: "faults"}
	folder, err := os.MkdirTemp("", "runpool-check-")
	if err != nil {
		v.err = err
		return v
	}
	defer func() { _ = os.RemoveAll(folder) }() // what stays is in the temporary folder
	overlay, good, bad, err := t.plant(list, folder)
	v.problems = bad
	if err != nil {
		v.err = err
		return v
	}
	if len(good) == 0 {
		return v
	}
	byFolder := map[string][]placed{}
	for _, p := range good {
		byFolder[p.folder()] = append(byFolder[p.folder()], p)
	}
	told, err := t.buildPlanted(ctx, folder, overlay, byFolder)
	if err != nil {
		v.err = err
		return v
	}
	var (
		mu    sync.Mutex
		all   sync.WaitGroup
		turns = make(chan bool, runtime.GOMAXPROCS(0))
	)
	for in, here := range byFolder {
		binary := filepath.Join(folder, path.Base(in)+".test")
		if _, err := os.Stat(binary); err != nil {
			v.add(told[in]...)
			v.left = append(v.left, fmt.Sprintf("%d faults of %s, which does not build", len(here), in))
			continue
		}
		run := func(number string, limit time.Duration, pattern string) (output, error) {
			turns <- true
			defer func() { <-turns }()
			return t.start(ctx, t.path(in), slices.Concat(offline, nowhere, []string{chosen + "=" + number}),
				binary, "-test.v", "-test.timeout="+limit.String(), "-test.run="+pattern)
		}
		all.Go(func() {
			found, without, err := t.unplanted(here, run)
			mu.Lock()
			v.add(found...)
			v.err = errors.Join(v.err, err)
			mu.Unlock()
			for _, p := range without {
				all.Go(func() {
					o, err := run(strconv.Itoa(p.number), limit, exactly(p.Test))
					mu.Lock()
					defer mu.Unlock()
					if err != nil {
						v.err = errors.Join(v.err, err)
						return
					}
					v.read++
					if what := passes(o); what != "" {
						v.add(p.problem("%s "+what, p.Test))
					}
				})
			}
		})
	}
	all.Wait()
	return v
}

// buildPlanted compiles the tests of each package, with every fault in them,
// and gives what is wrong with those that did not compile.
func (t *tree) buildPlanted(ctx context.Context, folder string, overlay map[string]string, byFolder map[string][]placed) (map[string][]problem, error) {
	apart := &tree{root: folder}
	body, err := json.Marshal(map[string]any{"Replace": overlay})
	if err == nil {
		err = apart.write("overlay.json", string(body))
	}
	if err != nil {
		return nil, err
	}
	args := slices.Concat([]string{"test", "-c", "-vet=off"}, raced, []string{"-overlay=" + apart.path("overlay.json"), "-o", folder + string(filepath.Separator)})
	for in := range byFolder {
		args = append(args, "./"+in)
	}
	o, err := t.start(ctx, t.root, offline, "go", args...)
	if err != nil || o.code == 0 {
		return nil, err
	}
	told := map[string][]problem{}
	for in, here := range byFolder {
		for _, m := range misplanted.FindAllStringSubmatch(o.stderr, -1) {
			number, _ := strconv.Atoi(m[1]) //nolint:errcheck // the pattern takes digits alone
			if at := slices.IndexFunc(here, func(p placed) bool { return p.number == number }); at >= 0 {
				told[in] = append(told[in], here[at].problem("it does not compile: %s", m[2]))
			}
		}
	}
	if len(told) == 0 {
		return nil, fmt.Errorf("the tests do not build with the faults: %s", o.said())
	}
	return told, nil
}

// misplanted is what the compiler says of the text of a fault.
var misplanted = regexp.MustCompile(`(?m)^\S+\.fault(\d+):\d+: (.+)$`)

// exactly is the pattern of one test and of nothing else.
func exactly(name string) string {
	parts := strings.Split(name, "/")
	for i, part := range parts {
		parts[i] = "^" + regexp.QuoteMeta(part) + "$"
	}
	return strings.Join(parts, "/")
}

// unplanted runs the tests with no fault, since one that fails by itself or
// is not there refuses nothing. It gives the faults whose test passed.
func (t *tree) unplanted(here []placed, run func(string, time.Duration, string) (output, error)) (found []problem, good []placed, err error) {
	var tops []string
	for _, p := range here {
		top, _, _ := strings.Cut(p.Test, "/")
		tops = append(tops, regexp.QuoteMeta(top))
	}
	slices.Sort(tops)
	o, err := run("", faultsLimit, "^("+strings.Join(slices.Compact(tops), "|")+")$")
	if err != nil {
		return nil, nil, err
	}
	for _, p := range here {
		m := regexp.MustCompile(`(?m)^\s*--- (PASS|FAIL|SKIP): ` + regexp.QuoteMeta(p.Test) + ` \(`).FindStringSubmatch(o.stdout)
		switch {
		case m == nil:
			found = append(found, p.problem("there is no test %s in %s", p.Test, p.folder()))
		case m[1] == "PASS":
			good = append(good, p)
		default:
			found = append(found, p.problem("%s does not pass without it", p.Test))
		}
	}
	return found, good, nil
}

// passes says in what way a test did not refuse its fault, and is empty when it
// did.
func passes(o output) string {
	switch {
	case o.code == 0:
		return "passes with it"
	case strings.Contains(o.stdout+o.stderr, "panic: test timed out after "):
		return "does not end with it, and a test has to fail by itself"
	}
	return ""
}
