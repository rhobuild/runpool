// Command build compiles the programs that Runpool ships, the controller,
// the supervisor of its capsule and, for Linux alone, the helper that runs
// beside a job, into dist/OS/ARCH/. The Dockerfiles
// in build/ copy them from there, so a program is compiled once and
// by the Go of go.mod, and no image has a compiler of its own.
//
// Go writes into each program the tag of its commit, the commit and its
// date, and marks a program that was built from a changed tree. With
// -buildvcs=true it fails when git is missing, where it would otherwise
// leave all that out and say nothing.
//
// Usage, from the root of the repository:
//
//	go run ./tools/build
//	go run ./tools/build -platform linux/amd64 -platform linux/arm64
//
// A verb makes what goes beside the programs: the static iptables, or the pack
// of its sources that a release gives with it.
//
//	go run ./tools/build iptables -architecture arm64
//	go run ./tools/build sources
//
// The last one makes the image itself, for every architecture, from its programs,
// which it compiles, and the iptables of each, which the verb above has to have made.
// BuildKit runs for it in a container of its own, which has every right on the engine
// and is removed at the end:
//
//	go run ./tools/build image
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP) //nolint:forbidigo // the first context of the program
	defer stop()
	verb, arguments := programs, os.Args[1:]
	if len(arguments) > 0 {
		switch arguments[0] {
		case "iptables":
			verb, arguments = tools, arguments[1:]
		case "sources":
			verb, arguments = sources, arguments[1:]
		case "image":
			verb, arguments = whole, arguments[1:]
		}
	}
	if err := verb(ctx, arguments); err != nil {
		fmt.Fprintln(os.Stderr, "build:", err)
		os.Exit(1)
	}
}

// parse takes the flags of a verb, and ends the program at a word that is none.
func parse(flags *flag.FlagSet, arguments []string) {
	if err := flags.Parse(arguments); err != nil || flags.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "build: unexpected argument %q\n", flags.Arg(0))
		os.Exit(2)
	}
}

// programs compiles the programs of the module, for each platform that is asked.
func programs(ctx context.Context, arguments []string) error {
	flags := flag.NewFlagSet("build", flag.ExitOnError)
	var platforms []string
	flags.Func("platform", "a platform to build for, as OS/ARCH; repeat it for more (default linux on this machine's architecture)",
		func(value string) error {
			platforms = append(platforms, value)
			return nil
		})
	capsuleImage := flags.String("capsule-image", "", "the capsule that the controller launches, by its digest (default: the one of a development build)")
	parse(flags, arguments)
	if len(platforms) == 0 {
		platforms = []string{"linux/" + runtime.GOARCH}
	}
	for _, platform := range platforms {
		if err := build(ctx, ".", platform, *capsuleImage); err != nil {
			return err
		}
	}
	return nil
}

// build compiles the programs of the module in root for one platform.
func build(ctx context.Context, root, platform, capsuleImage string) error {
	goos, goarch, both := strings.Cut(platform, "/")
	if !both || goos == "" || goarch == "" {
		return fmt.Errorf("platform %q is not of the form OS/ARCH", platform)
	}
	flags := "-s -w"
	if capsuleImage != "" {
		flags += " -X main.capsuleImage=" + capsuleImage
	}
	settings, err := exact(ctx, root)
	if err != nil {
		return err
	}
	out := filepath.Join("dist", goos, goarch)
	command := exec.CommandContext(ctx, "go", append([]string{"build", "-trimpath", "-buildvcs=true", "-ldflags", flags,
		"-o", out + string(filepath.Separator)}, packages(goos)...)...)
	command.Dir = root
	command.Env = append(os.Environ(), append(settings, "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+goarch)...)
	command.Stdout, command.Stderr = os.Stderr, os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("%s: %w", platform, err)
	}
	fmt.Println(filepath.ToSlash(out))
	return nil
}

// exact are the settings of Go that enter a program or its licences. A person may have
// others, in his environment or by `go env -w`, and what ships would have other bytes on
// his computer. The version of Go is the one of go.mod too, since the go command takes a
// newer one that the computer has.
func exact(ctx context.Context, root string) ([]string, error) {
	settings := []string{"GOFLAGS=-mod=readonly", "GOWORK=off", "GOAMD64=v1", "GOARM64=v8.0", "GOFIPS140=off", "GOEXPERIMENT="}
	list := exec.CommandContext(ctx, "go", "list", "-m", "-f", "go{{.GoVersion}}")
	list.Dir, list.Env, list.Stderr = root, append(os.Environ(), settings...), os.Stderr
	version, err := list.Output()
	if err != nil {
		return nil, fmt.Errorf("the version of Go in go.mod: %w", err)
	}
	return append(settings, "GOTOOLCHAIN="+strings.TrimSpace(string(version))), nil
}

// packages are those of the programs that ship for a system. A capsule is a
// container of Linux, so a helper of another system would serve nobody.
func packages(goos string) []string {
	every := []string{"./cmd/runpool", "./cmd/capsule-supervisor"}
	if goos == "linux" {
		every = append(every, "./cmd/runpool-helper")
	}
	return every
}
