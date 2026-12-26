// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package iptables

import (
	"bytes"
	"context"
	"debug/elf"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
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

// folders are where each source is opened, by its name.
func folders() map[string]string {
	all := map[string]string{}
	for _, s := range Sources() {
		all[s.Name] = work + "/" + s.Folder()
	}
	return all
}

// built is where the build leaves the program.
func built() string { return folders()["iptables"] + "/iptables/" + Program }

// step is one command inside the build image, in a folder of the build.
type step struct {
	folder  string
	command []string
}

// steps are the whole build, and what the page of a pack tells. Each library
// is static and the program is linked with -all-static, so nothing of the
// build image enters it but the start and support code of its compiler.
func steps(t target, jobs int) []step {
	folder := folders()
	var all []step
	for _, s := range Sources() {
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
		step{libc + "/include", []string{"ln", "-s", "/usr/include/linux", "/usr/include/asm-generic", "/usr/include/" + t.triplet + "/asm", "."}},
		step{folder["libmnl"], configure()},
		step{folder["libmnl"], run("install")},
		step{folder["libnftnl"], configure()},
		step{folder["libnftnl"], run("install")},
		step{folder["iptables"], configure("--disable-connlabel", "--disable-libnfnetlink")},
		step{folder["iptables"], run("LDFLAGS=-all-static")},
		step{folder["iptables"], []string{"strip", "iptables/" + Program}},
	)
}

// Build makes the program for one architecture, and leaves it with its names,
// its licences and its notice in a folder that is not there yet. The folder is
// there when all is right, and not before.
//
// The sources are opened inside the container and never on this computer:
// two of their files differ by nothing but the case of a letter, which some
// file systems take for one.
func Build(ctx context.Context, docker Docker, client *http.Client, architecture, output string) error {
	t, ok := targetOf(architecture)
	if !ok {
		return fmt.Errorf("no build image for the architecture %q", architecture)
	}
	return build(ctx, docker, client, Sources(), t, output)
}

func build(ctx context.Context, docker Docker, client *http.Client, sources []Source, t target, output string) error {
	if _, err := os.Lstat(output); !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(err, fmt.Errorf("%s has to be a new folder", output))
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	scratch, err := os.MkdirTemp(filepath.Dir(output), filepath.Base(output)+".")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(scratch) }() // what is left there is not delivered
	archives, made := filepath.Join(scratch, "archives"), filepath.Join(scratch, "made")
	if err := errors.Join(os.Mkdir(archives, 0o755), os.Mkdir(made, 0o755)); err != nil {
		return err
	}
	for _, s := range sources {
		archive, err := fetch(ctx, client, s)
		if err != nil {
			return err
		}
		if err := atomicfile.Replace(filepath.Join(archives, s.Archive()), archive, 0o644, -1, -1); err != nil {
			return err
		}
	}
	if err := compile(ctx, docker, t, archives, made); err != nil {
		return err
	}
	return os.Rename(made, output)
}

const (
	// longest is how long the container of a build may live. It ends by itself
	// after it, also when nobody is left to remove it.
	longest = "3600"
	// removeTime is how long Docker has to take that container away.
	removeTime = 30 * time.Second
)

// compile does every step in one container of the build image, which goes
// away however it ends.
func compile(ctx context.Context, docker Docker, t target, archives, output string) (err error) {
	platform := "linux/" + t.architecture
	if _, err := docker(ctx, "pull", "--quiet", "--platform", platform, t.image); err != nil {
		return fmt.Errorf("bring the build image: %w", err)
	}
	container, err := docker(ctx, "run", "--detach", "--rm", "--platform", platform,
		"--network", "none", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--workdir", work, t.image, "sleep", longest)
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
	for _, s := range steps(t, runtime.NumCPU()) {
		command := append([]string{"exec", "--workdir", s.folder, container}, s.command...)
		if _, err := docker(ctx, command...); err != nil {
			return fmt.Errorf("%v: %w", s.command, err)
		}
	}
	return collect(ctx, docker, t, container, output)
}

// collect takes from the container what is delivered, once the program is
// seen to be the one that the recipe gives.
func collect(ctx context.Context, docker Docker, t target, container, output string) error {
	licences := filepath.Join(output, "licences")
	if err := os.MkdirAll(filepath.Join(licences, "gcc"), 0o755); err != nil {
		return err
	}
	texts := map[string]string{} // where each one goes, by where it is
	for _, s := range Sources() {
		texts[folders()[s.Name]+"/"+s.Text] = s.Name
	}
	for _, text := range support {
		texts[text] = "gcc/" + path.Base(text)
	}
	take := func(from, to string) error {
		_, err := docker(ctx, "cp", container+":"+from, to)
		return err
	}
	for from, to := range texts {
		if err := take(from, filepath.Join(licences, filepath.FromSlash(to))); err != nil {
			return fmt.Errorf("the licence %s: %w", to, err)
		}
	}
	program := filepath.Join(output, Program)
	if err := take(built(), program); err != nil {
		return fmt.Errorf("the build left no program: %w", err)
	}
	if err := judge(program, t); err != nil {
		return fmt.Errorf("%s for %s: %w", Program, t.architecture, err)
	}
	for _, name := range Names() {
		if err := os.Symlink(Program, filepath.Join(output, name)); err != nil {
			return err
		}
	}
	return atomicfile.Replace(filepath.Join(output, "NOTICE"), []byte(Notice()), 0o644, -1, -1)
}

// judge refuses a program that asks for a loader or for a library, one of
// another architecture, and then any but the one whose checksum is recorded.
func judge(program string, t target) error {
	content, err := os.ReadFile(program)
	if err != nil {
		return err
	}
	file, err := elf.NewFile(bytes.NewReader(content))
	if err != nil {
		return err
	}
	if file.Machine != t.machine {
		return fmt.Errorf("it is for %s", file.Machine)
	}
	for _, part := range file.Progs {
		if part.Type == elf.PT_INTERP || part.Type == elf.PT_DYNAMIC {
			return errors.New("it is not static")
		}
	}
	return isSum(content, t.sha256)
}
