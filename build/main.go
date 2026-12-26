// Command build compiles the programs that Runpool ships, the controller
// and the supervisor of its capsule, into dist/OS/ARCH/. The Dockerfiles
// of this folder copy them from there, so a program is compiled once and
// by the Go of go.mod, and no image has a compiler of its own.
//
// Go writes into each program the tag of its commit, the commit and its
// date, and marks a program that was built from a changed tree. With
// -buildvcs=true it fails when git is missing, where it would otherwise
// leave all that out and say nothing.
//
// Usage, from the root of the repository:
//
//	go run ./build
//	go run ./build -platform linux/amd64 -platform linux/arm64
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
	var platforms []string
	flag.Func("platform", "a platform to build for, as OS/ARCH; repeat it for more (default linux on this machine's architecture)",
		func(value string) error {
			platforms = append(platforms, value)
			return nil
		})
	capsuleImage := flag.String("capsule-image", "", "the capsule that the controller launches, by its digest (default: the one of a development build)")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintf(os.Stderr, "build: unexpected argument %q\n", flag.Arg(0))
		os.Exit(2)
	}
	if len(platforms) == 0 {
		platforms = []string{"linux/" + runtime.GOARCH}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM) //nolint:forbidigo // the first context of the program
	defer stop()
	for _, platform := range platforms {
		if err := build(ctx, ".", platform, *capsuleImage); err != nil {
			fmt.Fprintln(os.Stderr, "build:", err)
			os.Exit(1)
		}
	}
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
	out := filepath.Join("dist", goos, goarch)
	command := exec.CommandContext(ctx, "go", "build", "-trimpath", "-buildvcs=true", "-ldflags", flags,
		"-o", out+string(filepath.Separator), "./cmd/runpool", "./cmd/capsule-supervisor")
	command.Dir = root
	command.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+goarch)
	command.Stdout, command.Stderr = os.Stderr, os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("%s: %w", platform, err)
	}
	fmt.Println(filepath.ToSlash(out))
	return nil
}
