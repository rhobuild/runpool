// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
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

// faultLimit ends one test. A test that waits for ever does not refuse a fault:
// it would take this long each time, and say nothing of it. One that ends by
// itself needs some seconds, and many more on a computer that is busy. The limit
// of the call is that of the whole list.
const faultLimit = time.Minute

// systems have a machine each on GitHub that gives this call. A fault that only
// another one could judge would be left by every computer.
var systems = []string{"linux", "darwin"}

// judgeFaults plants each fault of the list and runs the one test that has to
// refuse it. A test that this computer has not is left to one that has it.
func judgeFaults(ctx context.Context, t *tree, _ asked) verdict {
	var here []faults.Fault
	var unjudged []problem
	elsewhere := map[string]int{}
	for _, f := range faults.List {
		switch {
		case f.System != "" && !slices.Contains(systems, f.System):
			unjudged = append(unjudged, placed{Fault: f}.problem("no machine of GitHub has the system %q", f.System))
		case f.System != "" && f.System != runtime.GOOS:
			elsewhere[f.System]++
		default:
			here = append(here, f)
		}
	}
	v := refused(ctx, t, here, anywhere)
	v.add(unjudged...)
	for _, system := range systems {
		if count := elsewhere[system]; count > 0 {
			v.waits = append(v.waits, fmt.Sprintf("%d faults, which need %s", count, system))
		}
	}
	if len(faults.Engine) > 0 {
		v.waits = append(v.waits, fmt.Sprintf("%d faults, which need a Docker host", len(faults.Engine)))
	}
	return v
}

// refused builds each package once, with all of its faults, and then runs each
// test alone, as many at a time as there are processors.
func refused(ctx context.Context, t *tree, list []faults.Fault, w where) verdict {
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
	rounds := inRounds(byFolder)
	told, err := t.buildPlanted(ctx, folder, overlay, byFolder, rounds, w)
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
		binary := filepath.Join(folder, rounds[in], path.Base(in)+".test")
		if runtime.GOOS == "windows" {
			binary += ".exe"
		}
		if _, err := os.Stat(binary); err != nil {
			mu.Lock() // the packages before this one are being judged
			// When all of it built, the folder has no test.
			if told == nil {
				for _, p := range here {
					v.add(p.untested())
				}
			} else {
				v.add(told[in]...)
				v.left = append(v.left, fmt.Sprintf("%d faults of %s, which does not build", len(here), in))
			}
			mu.Unlock()
			continue
		}
		run := func(number string, limit time.Duration, pattern string) (output, error) {
			turns <- true
			defer func() { <-turns }()
			return t.start(ctx, t.path(in), slices.Concat(offline, w.environment, []string{chosen + "=" + number}),
				binary, "-test.v=test2json", "-test.timeout="+limit.String(), "-test.run="+pattern)
		}
		all.Go(func() {
			found, without, err := t.unplanted(here, func(pattern string) (output, error) { return run("", w.whole, pattern) })
			mu.Lock()
			v.add(found...)
			v.err = cmp.Or(v.err, err) // one that ends the list ends each run
			mu.Unlock()
			for _, p := range without {
				all.Go(func() {
					o, err := run(strconv.Itoa(p.number), w.each, exactly(p.Test))
					mu.Lock()
					defer mu.Unlock()
					if err != nil {
						v.err = cmp.Or(v.err, err)
						return
					}
					v.read++
					if what := p.passes(o); what != "" {
						v.add(p.problem("%s "+what, p.Test))
					}
				})
			}
		})
	}
	all.Wait()
	return v
}

// inRounds gives the round in which each package is compiled. Go names a program
// after its package, and one call of it refuses two packages of one name.
func inRounds(byFolder map[string][]placed) map[string]string {
	rounds, before := map[string]string{}, map[string]int{}
	for in := range byFolder {
		rounds[in] = strconv.Itoa(before[path.Base(in)])
		before[path.Base(in)]++
	}
	return rounds
}

// buildPlanted compiles the tests of each package, with every fault in them,
// and gives what is wrong with those that did not compile. It builds as the tests
// are built, so that the two share what no fault changes.
func (t *tree) buildPlanted(ctx context.Context, folder string, overlay map[string]string, byFolder map[string][]placed, rounds map[string]string, w where) (map[string][]problem, error) {
	apart := &tree{root: folder}
	body, err := json.Marshal(map[string]any{"Replace": overlay})
	if err == nil {
		err = apart.write("overlay.json", string(body))
	}
	if err != nil {
		return nil, err
	}
	args := slices.Concat([]string{"test", "-c", "-vet=off"}, w.flags, []string{"-overlay=" + apart.path("overlay.json"), "-o"})
	together := map[string][]string{}
	for in, round := range rounds {
		together[round] = append(together[round], "./"+in)
	}
	var (
		told    map[string][]problem // nil when all of them build
		unknown error                // that of a round where no fault is what does not build
	)
	for round, packages := range together {
		o, err := t.start(ctx, t.root, slices.Concat(offline, w.environment), "go",
			slices.Concat(args, []string{apart.path(round) + string(filepath.Separator)}, packages)...)
		if err != nil {
			return nil, err
		}
		if o.code == 0 {
			continue
		}
		here := uncompiled(o, byFolder)
		if len(here) == 0 {
			unknown = fmt.Errorf("the tests do not build with the faults: %s", o.said())
			continue
		}
		if told == nil {
			told = map[string][]problem{}
		}
		maps.Copy(told, here) // two rounds say the same of a package that both import
	}
	if told != nil {
		return told, nil
	}
	return nil, unknown
}

// uncompiled gives the faults that do not compile, by their packages.
func uncompiled(o output, byFolder map[string][]placed) map[string][]problem {
	told := map[string][]problem{}
	for in, here := range byFolder {
		for _, m := range misplanted.FindAllStringSubmatch(o.stderr, -1) {
			number, _ := strconv.Atoi(m[1]) //nolint:errcheck // the pattern takes digits alone
			if at := slices.IndexFunc(here, func(p placed) bool { return p.number == number }); at >= 0 {
				told[in] = append(told[in], here[at].problem("it does not compile: %s", m[2]))
			}
		}
	}
	return told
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
// is not there refuses nothing. It gives the faults whose test passed, and none
// when the tests broke off, since one that had no turn is not one that is gone.
func (t *tree) unplanted(here []placed, run func(pattern string) (output, error)) (found []problem, good []placed, err error) {
	var tops []string
	for _, p := range here {
		top, _, _ := strings.Cut(p.Test, "/")
		tops = append(tops, regexp.QuoteMeta(top))
	}
	slices.Sort(tops)
	o, err := run("^(" + strings.Join(slices.Compact(tops), "|") + ")$")
	if err != nil {
		return nil, nil, err
	}
	if !finished.MatchString(o.stdout) {
		return []problem{{path: here[0].folder(), what: fmt.Sprintf("its tests broke off with no fault, and %d faults are not judged: the program ended with %d", len(here), o.code),
			detail: strings.Split(strings.TrimSpace(marks.Replace(strings.TrimSpace(o.stdout)+"\n"+o.stderr)), "\n")}}, nil, nil
	}
	for _, p := range here {
		switch word := p.ended(o); {
		case word == "" && p.gone(o):
			found = append(found, p.untested())
		case word == "PASS":
			good = append(good, p)
		default:
			found = append(found, p.problem("%s does not pass without it", p.Test))
		}
	}
	return found, good, nil
}

var (
	// finished is the last word of a program that ran each test it was asked for.
	// A panic, and an exit or a limit in the middle, leave it out. With
	// -test.v=test2json the program puts a mark before each word of its own, so
	// that what a test prints is not taken for one.
	finished = regexp.MustCompile(`(?m)\x16(PASS|FAIL)$`)
	marks    = strings.NewReplacer("\x0e", "", "\x0f", "", "\x16", "", "\x1b", "")
)

func (p placed) untested() problem {
	return p.problem("there is no test %s in %s", p.Test, p.folder())
}

// gone says of a test with no word that it is not there. One had no turn when the
// test above it failed or was skipped first.
func (p placed) gone(o output) bool {
	for at := strings.LastIndex(p.Test, "/"); at >= 0; at = strings.LastIndex(p.Test, "/") {
		p.Test = p.Test[:at]
		if word := p.ended(o); word != "" {
			return word == "PASS"
		}
	}
	return true
}

// ended is the word with which the test ended, and is empty when it did not say
// one.
func (p placed) ended(o output) string {
	m := regexp.MustCompile(`\x16\s*--- (PASS|FAIL|SKIP): ` + regexp.QuoteMeta(p.Test) + ` \(`).FindStringSubmatch(o.stdout)
	if m == nil {
		return ""
	}
	return m[1]
}

// passes says in what way a test did not refuse its fault, and is empty when it
// did. The test has to say it: a program that the system ended, for want of
// memory for one, says nothing of the fault.
func (p placed) passes(o output) string {
	switch {
	case o.code == 0:
		return "passes with it"
	case strings.Contains(o.stdout+o.stderr, "panic: test timed out after "):
		return "does not end with it, and a test has to fail by itself"
	case p.ended(o) != "FAIL":
		return fmt.Sprintf("does not say that it fails with it: its program ended with %d", o.code)
	}
	return ""
}
