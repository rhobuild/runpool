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

	"github.com/rhobuild/runpool/v2/tools/cell"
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
}

// readCell reads the name of the machine for a check that needs one. It has to be there,
// because the suites make networks and containers that have every right.
func readCell(of string, args []string) (asked, error) {
	flags := flag.NewFlagSet(of, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	name := flags.String("cell", "", "")
	var release cell.Release
	if of == docker { // a workflow gives each of these in every run, and they are empty in the one of a change
		flags.StringVar(&release.Controller, "controller", "", "")
		flags.StringVar(&release.Capsule, "capsule", "", "")
		flags.StringVar(&release.Version, "version", "", "")
	}
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return asked{help: true}, nil
	case err != nil:
		return asked{}, err
	case flags.NArg() > 0:
		return asked{}, fmt.Errorf("%s takes nothing but its flags, and this is %q", of, flags.Arg(0))
	case *name == "":
		return asked{}, fmt.Errorf("%s needs -cell NAME, the machine that it runs on: it makes containers with every right there. The names are %v",
			of, cell.All)
	}
	machine, err := cell.Parse(*name)
	if err == nil && release != (cell.Release{}) {
		err = release.Named()
	}
	if err != nil {
		return asked{}, err
	}
	return asked{machine: machine, release: release, checks: slices.DeleteFunc(slices.Clone(checks), func(c check) bool { return c.name != of })}, nil
}

// judgeDocker runs the suites that need an engine, on the machine that was named and
// on no other. Once all of them hold, it leaves the proof of that.
func judgeDocker(ctx context.Context, t *tree, ask asked) verdict {
	v := verdict{unit: "tests"}
	// A person may have set the command to ask another engine than the suites do, or
	// for the images of another platform.
	t = t.over(anyPlatform[0], "DOCKER_CONTEXT=default")
	facts, none, err := t.isOn(ctx, ask.machine)
	if none != "" {
		v.left = []string{"every suite, since " + none}
	}
	if v.err = err; none != "" || err != nil {
		return v
	}
	of := ask.release
	if of.Commit, v.err = t.commit(ctx); v.err != nil {
		return v
	}
	proof := cell.Proof{Release: of, Engine: facts}
	starts, made := tagOf(capsule.name), verdict{}
	if of.Capsule == "" {
		made = t.hold(ctx, capsule)
	} else {
		starts = of.Capsule
		proof.Program, made = t.released(ctx, "linux/"+ask.machine.Architecture, of)
	}
	if made.code() != holds {
		made.left = append(made.left, "every suite, since the capsule that one of them starts does not hold")
		return made
	}
	if _, v.err = t.run(ctx, nil, "docker", "tag", starts, developed); v.err != nil {
		return v
	}
	for _, folder := range slices.Sorted(maps.Keys(waiting)) {
		if waiting[folder] != aDocker {
			continue
		}
		if v.join(folder, t.suite(ctx, folder, besideDocker)); v.err != nil {
			return v
		}
	}
	if v.code() == holds {
		v.err = t.leave(proof)
	}
	return v
}

// isOn holds the engine that answers to the name of its machine, and gives what the
// engine says of itself. It says why when there is none.
func (t *tree) isOn(ctx context.Context, machine cell.Cell) (facts cell.Facts, none string, err error) {
	if _, none, err = t.engine(ctx); none != "" || err != nil {
		return facts, none, err
	}
	if facts, err = t.facts(ctx); err != nil {
		return facts, "", err
	}
	if different := machine.Differences(facts.Cell); len(different) > 0 {
		return facts, "", fmt.Errorf("this machine is not %s: %s", machine, strings.Join(different, "; "))
	}
	return facts, "", nil
}

// facts is what the engine that answers here says of itself.
func (t *tree) facts(ctx context.Context) (cell.Facts, error) {
	return cell.Read(ctx, func(ctx context.Context, args ...string) ([]byte, error) {
		o, err := t.run(ctx, nil, "docker", args...)
		return []byte(o.stdout), err
	})
}

// suite runs the tests of one folder, and tells what they leave on the engine. The
// folders go one after the other: some measure the whole machine.
func (t *tree) suite(ctx context.Context, folder string, with where) verdict {
	before, err := t.objects(ctx)
	if err != nil {
		return verdict{unit: "tests", err: err}
	}
	v := t.tested(ctx, asked{packages: []string{t.path(folder)}}, with)
	if v.err == nil {
		v.err = t.leaves(ctx, &v, folder, before)
	}
	return v
}

// leaves tells what an engine has that it had not before.
func (t *tree) leaves(ctx context.Context, v *verdict, path string, before []string) error {
	after, err := t.objects(ctx)
	for _, one := range after {
		if !slices.Contains(before, one) {
			v.add(problem{path: path, what: "its tests leave " + one})
		}
	}
	return err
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
