// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package iptables

import (
	"context"
	"debug/elf"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
)

// Docker runs one docker command and gives back what it wrote on standard
// output. What it wrote on standard error is shown.
type Docker func(ctx context.Context, arguments ...string) (string, error)

// Where the build lives inside the build image. The paths are fixed because
// a compiler writes them into what it makes.
const (
	work  = "/work"
	libc  = work + "/musl"
	parts = work + "/parts"
	cc    = libc + "/bin/musl-gcc"
)

// step is one command inside the build image, in a folder of the build.
type step struct {
	folder  string
	command []string
}

// steps are the whole build. Each library is static and the program is
// linked with -all-static, so nothing of the build image enters it but the
// start and support code of its compiler.
func steps(architecture string, jobs int) []step {
	folder := make(map[string]string)
	var all []step
	for _, s := range Sources() {
		folder[s.Name] = work + "/" + s.Folder()
		all = append(all, step{work, []string{"tar", "--no-same-owner", "-xf", "archives/" + s.Archive()}})
	}
	run := func(arguments ...string) []string {
		return append([]string{"make", "-j" + strconv.Itoa(jobs)}, arguments...)
	}
	configure := func(more ...string) []string {
		return append([]string{
			"env", "CC=" + cc, "CFLAGS=-O2", "LDFLAGS=-static", "PKG_CONFIG_LIBDIR=" + parts + "/lib/pkgconfig",
			"./configure", "--prefix=" + parts, "--enable-static", "--disable-shared",
		}, more...)
	}
	return append(all,
		step{folder["musl"], []string{"./configure", "--prefix=" + libc, "--disable-shared"}},
		step{folder["musl"], run("install")},
		// The headers of the kernel are those of the build image: musl has
		// none, and looks nowhere but in its own folder.
		step{libc + "/include", []string{"ln", "-s", "/usr/include/linux", "/usr/include/asm-generic", "/usr/include/" + triplets[architecture] + "/asm", "."}},
		step{folder["libmnl"], configure()},
		step{folder["libmnl"], run("install")},
		step{folder["libnftnl"], configure()},
		step{folder["libnftnl"], run("install")},
		step{folder["iptables"], configure("--disable-connlabel", "--disable-libnfnetlink")},
		step{folder["iptables"], run("LDFLAGS=-all-static")},
		step{folder["iptables"], []string{"strip", "iptables/" + Program}},
	)
}

// Build makes the program for one architecture and leaves it with its names,
// its licences and its notice in a new folder.
//
// The sources are opened inside the container and never on this computer:
// two of their files differ by nothing but the case of a letter, which some
// file systems take for one.
func Build(ctx context.Context, docker Docker, client *http.Client, architecture, output string) error {
	image, ok := builders[architecture]
	if !ok {
		return fmt.Errorf("no build image for the architecture %q", architecture)
	}
	if err := os.MkdirAll(output, 0o755); err != nil {
		return err
	}
	scratch, err := os.MkdirTemp(output, "scratch-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(scratch) }() // What is left there is not delivered.
	archives := filepath.Join(scratch, "archives")
	if err := os.Mkdir(archives, 0o755); err != nil {
		return err
	}
	for _, s := range Sources() {
		if _, err := Fetch(ctx, client, s, archives); err != nil {
			return err
		}
	}
	return compile(ctx, docker, image, architecture, archives, output)
}

// removeTime is how long Docker has to take the container of the build away.
const removeTime = 30 * time.Second

// compile does every step in one container of the build image, which goes
// away however it ends.
func compile(ctx context.Context, docker Docker, image, architecture, archives, output string) (err error) {
	if _, err := docker(ctx, "pull", "--quiet", "--platform", "linux/"+architecture, image); err != nil {
		return fmt.Errorf("bring the build image: %w", err)
	}
	container, err := docker(ctx, "run", "--detach", "--platform", "linux/"+architecture,
		"--network", "none", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--workdir", work, image, "sleep", "infinity")
	if err != nil {
		return fmt.Errorf("start the build image: %w", err)
	}
	container = strings.TrimSpace(container)
	defer func() {
		ending, cancel := context.WithTimeout(context.WithoutCancel(ctx), removeTime) //nolint:forbidigo // the container goes also when the build was stopped
		defer cancel()
		if _, left := docker(ending, "rm", "--force", container); left != nil {
			err = errors.Join(err, fmt.Errorf("remove the container of the build, %s: %w", container, left))
		}
	}()
	if _, err := docker(ctx, "cp", archives, container+":"+work); err != nil {
		return fmt.Errorf("give the archives to the build: %w", err)
	}
	for _, s := range steps(architecture, runtime.NumCPU()) {
		command := append([]string{"exec", "--workdir", s.folder, container}, s.command...)
		if _, err := docker(ctx, command...); err != nil {
			return fmt.Errorf("%v: %w", s.command, err)
		}
	}
	return collect(ctx, docker, container, output, architecture)
}

// collect takes from the container what is delivered, once it is seen that
// the program is static and of the right architecture.
func collect(ctx context.Context, docker Docker, container, output, architecture string) error {
	if err := os.Mkdir(filepath.Join(output, "licences"), 0o755); err != nil {
		return err
	}
	for _, s := range Sources() {
		from := container + ":" + work + "/" + s.Folder()
		if _, err := docker(ctx, "cp", from+"/"+s.Text, filepath.Join(output, "licences", s.Name)); err != nil {
			return fmt.Errorf("the licence of %s: %w", s.Name, err)
		}
		if s.Name != "iptables" {
			continue
		}
		if _, err := docker(ctx, "cp", from+"/iptables/"+Program, filepath.Join(output, Program)); err != nil {
			return fmt.Errorf("the build left no program: %w", err)
		}
	}
	if err := static(filepath.Join(output, Program), architecture); err != nil {
		return fmt.Errorf("%s: %w", Program, err)
	}
	for _, name := range Names() {
		if err := os.Symlink(Program, filepath.Join(output, name)); err != nil {
			return err
		}
	}
	return atomicfile.Replace(filepath.Join(output, "NOTICE"), []byte(Notice()), 0o644, -1, -1)
}

// machines are the names that ELF gives to the architectures, and triplets
// those that Debian gives to them.
var (
	machines = map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}
	triplets = map[string]string{"amd64": "x86_64-linux-gnu", "arm64": "aarch64-linux-gnu"}
)

// static refuses a program that asks for a loader or for a library, or that
// is of another architecture.
func static(path, architecture string) error {
	file, err := elf.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }() // It was only read.
	if file.Machine != machines[architecture] {
		return fmt.Errorf("it is for %s and not for %s", file.Machine, architecture)
	}
	for _, part := range file.Progs {
		if part.Type == elf.PT_INTERP || part.Type == elf.PT_DYNAMIC {
			return errors.New("it is not static")
		}
	}
	return nil
}
