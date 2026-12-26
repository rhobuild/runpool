// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/check/cell"
	"github.com/rhobuild/runpool/v2/check/faults"
)

// developed is the capsule that a program of this tree starts when no release says
// which, as cmd/runpool names it, and so the one that its suite starts.
const developed = "runpool-capsule:dev"

// dockerLimit is over callLimit, since the suites go one after the other. Its job
// installs an engine before, and ends in time for the gate that waits for it.
const dockerLimit = 15 * time.Minute

// besideDocker is what the suites run with. No folder waits, so a test that skips is
// told. They have no race detector, which needs C: one of them copies its own program
// into a container that has no library.
var besideDocker = where{
	environment: []string{"CGO_ENABLED=0", "RUNPOOL_DOCKER_CONTRACT=1", "RUNPOOL_CAPSULE_CONTRACT=1"},
	whole:       8 * time.Minute, // a wait of a suite may take five
	each:        time.Minute,
}

// readDocker reads the name of the machine. It has to be there, because the suites
// make networks and containers that have every right.
func readDocker(args []string) (asked, error) {
	flags := flag.NewFlagSet(docker, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	name := flags.String("cell", "", "")
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return asked{help: true}, nil
	case err != nil:
		return asked{}, err
	case flags.NArg() > 0:
		return asked{}, fmt.Errorf("%s takes nothing but -cell NAME, and this is %q", docker, flags.Arg(0))
	case *name == "":
		return asked{}, fmt.Errorf("%s needs -cell NAME, the machine that it runs on: it makes containers with every right there. The names are %v",
			docker, cell.All)
	}
	machine, err := cell.Parse(*name)
	if err != nil {
		return asked{}, err
	}
	return asked{machine: machine, checks: slices.DeleteFunc(slices.Clone(checks), func(c check) bool { return c.name != docker })}, nil
}

// judgeDocker runs what needs an engine, on the machine that was named and on no
// other: first the suites, and then the faults, whose tests may leave something.
func judgeDocker(ctx context.Context, t *tree, ask asked) verdict {
	v := verdict{unit: "tests and faults"}
	// A person may have set the command to ask another engine than the suites do, or
	// for the images of another platform.
	t = t.over(anyPlatform[0], "DOCKER_CONTEXT=default")
	none, err := t.isOn(ctx, ask.machine)
	if none != "" {
		v.left = []string{"every suite, since " + none}
	}
	if v.err = err; none != "" || err != nil {
		return v
	}
	if made := t.hold(ctx, capsule); made.code() != holds {
		made.left = append(made.left, "every suite, since the capsule that one of them starts does not hold")
		return made
	}
	if _, v.err = t.run(ctx, nil, "docker", "tag", tagOf(capsule.name), developed); v.err != nil {
		return v
	}
	for _, folder := range slices.Sorted(maps.Keys(waiting)) {
		if waiting[folder] != aDocker {
			continue
		}
		if v.join(folder, t.suite(ctx, folder)); v.err != nil {
			return v
		}
	}
	v.join("the faults", refused(ctx, t, faults.Engine, besideDocker))
	return v
}

// isOn holds the engine that answers to the name of its machine. It says why when
// there is none.
func (t *tree) isOn(ctx context.Context, machine cell.Cell) (none string, err error) {
	if _, none, err = t.engine(ctx); none != "" || err != nil {
		return none, err
	}
	facts, err := cell.Read(ctx, func(ctx context.Context, args ...string) ([]byte, error) {
		o, err := t.run(ctx, nil, "docker", args...)
		return []byte(o.stdout), err
	})
	if err != nil {
		return "", err
	}
	if different := machine.Differences(facts.Cell); len(different) > 0 {
		return "", fmt.Errorf("this machine is not %s: %s", machine, strings.Join(different, "; "))
	}
	return "", nil
}

// suite runs the tests of one folder, and tells what they leave on the engine. The
// folders go one after the other: some measure the whole machine.
func (t *tree) suite(ctx context.Context, folder string) verdict {
	before, err := t.objects(ctx)
	if err != nil {
		return verdict{err: err}
	}
	v := t.tested(ctx, asked{packages: []string{t.path(folder)}}, besideDocker)
	if v.err != nil {
		return v
	}
	after, err := t.objects(ctx)
	for _, one := range after {
		if !slices.Contains(before, one) {
			v.add(problem{path: folder, what: "its tests leave " + one})
		}
	}
	v.err = err
	return v
}

// objects names what an engine keeps until somebody removes it, but for the images.
func (t *tree) objects(ctx context.Context) (all []string, err error) {
	for _, kind := range []struct {
		what string
		list []string
	}{
		{"the container ", []string{"ps", "--all", "--format", "{{.Names}}"}},
		{"the network ", []string{"network", "ls", "--format", "{{.Name}}"}},
		{"the volume ", []string{"volume", "ls", "--format", "{{.Name}}"}},
	} {
		o, err := t.run(ctx, nil, "docker", kind.list...)
		if err != nil {
			return nil, err
		}
		for name := range strings.FieldsSeq(o.stdout) {
			all = append(all, kind.what+name)
		}
	}
	return all, nil
}
