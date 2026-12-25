// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package iptables

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// program is the smallest file that has what is asked of a program: its
// architecture and the kinds of its parts.
func program(t *testing.T, machine elf.Machine, parts ...elf.ProgType) []byte {
	t.Helper()
	header := elf.Header64{
		Ident: [elf.EI_NIDENT]byte{0x7f, 'E', 'L', 'F', byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)},
		Type:  uint16(elf.ET_EXEC), Machine: uint16(machine), Version: uint32(elf.EV_CURRENT),
		Phoff: 64, Ehsize: 64, Phentsize: 56, Phnum: uint16(len(parts)),
	}
	var out bytes.Buffer
	if err := binary.Write(&out, binary.LittleEndian, header); err != nil {
		t.Fatal(err)
	}
	for _, kind := range parts {
		if err := binary.Write(&out, binary.LittleEndian, elf.Prog64{Type: uint32(kind)}); err != nil {
			t.Fatal(err)
		}
	}
	return out.Bytes()
}

func TestOnlyAStaticProgramOfTheArchitectureIsTaken(t *testing.T) {
	for _, test := range []struct {
		name    string
		content []byte
		taken   bool
	}{
		{"static", program(t, elf.EM_AARCH64, elf.PT_LOAD), true},
		{"of another architecture", program(t, elf.EM_X86_64, elf.PT_LOAD), false},
		{"asks for a loader", program(t, elf.EM_AARCH64, elf.PT_LOAD, elf.PT_INTERP), false},
		{"asks for libraries", program(t, elf.EM_AARCH64, elf.PT_LOAD, elf.PT_DYNAMIC), false},
		{"no program", []byte("#!/bin/sh\n"), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "program")
			if err := os.WriteFile(path, test.content, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := static(path, "arm64"); (err == nil) != test.taken {
				t.Errorf("the error is %v", err)
			}
		})
	}
}

// builder is a Docker that notes what it is asked and leaves the files that
// are copied out of it.
type builder struct {
	asked   [][]string
	started string
	program []byte
	breaks  string
	// stop is called at the first step of the build, and limited says that
	// the last question had a limit of time.
	stop    func()
	limited bool
}

func (b *builder) docker(ctx context.Context, arguments ...string) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	b.asked = append(b.asked, arguments)
	_, b.limited = ctx.Deadline()
	if b.stop != nil && arguments[0] == "exec" {
		b.stop()
	}
	if b.breaks != "" && slices.Contains(arguments, b.breaks) {
		return "", errors.New("it broke")
	}
	if arguments[0] == "run" {
		b.started = strings.Join(arguments, " ")
	}
	if arguments[0] == "cp" && strings.HasPrefix(arguments[1], "made:") {
		return "", os.WriteFile(arguments[2], b.program, 0o755)
	}
	return "made\n", nil
}

func (b *builder) removed() bool {
	return slices.ContainsFunc(b.asked, func(one []string) bool { return slices.Equal(one, []string{"rm", "--force", "made"}) })
}

func TestTheBuildHasNoNetworkAndLeavesNothing(t *testing.T) {
	for _, test := range []struct {
		name    string
		breaks  string
		program elf.Machine
		built   bool
	}{
		{"all goes well", "", elf.EM_X86_64, true},
		{"a step breaks", "strip", elf.EM_X86_64, false},
		{"the program is of another architecture", "", elf.EM_AARCH64, false},
		{"the container stays", "rm", elf.EM_X86_64, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			b := &builder{breaks: test.breaks, program: program(t, test.program, elf.PT_LOAD)}
			output := t.TempDir()
			err := compile(t.Context(), b.docker, "image", "amd64", "archives", output)
			if (err == nil) != test.built {
				t.Fatalf("the error is %v", err)
			}
			if !strings.Contains(b.started, "--network none") || !strings.Contains(b.started, "--cap-drop ALL") {
				t.Errorf("the build runs with %q", b.started)
			}
			if !b.removed() {
				t.Error("the container of the build is still there")
			}
			if !test.built {
				return
			}
			for _, name := range Names() {
				if to, err := os.Readlink(filepath.Join(output, name)); err != nil || to != Program {
					t.Errorf("%s points at %q, %v", name, to, err)
				}
			}
			for _, s := range Sources() {
				if _, err := os.Stat(filepath.Join(output, "licences", s.Name)); err != nil {
					t.Error(err)
				}
			}
		})
	}
}

func TestABuildThatIsStoppedLeavesNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	b := &builder{stop: cancel}
	if err := compile(ctx, b.docker, "image", "amd64", "archives", t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Errorf("the error is %v", err)
	}
	if !b.removed() || !b.limited {
		t.Errorf("Docker was asked %q, with a limit of time: %v", b.asked, b.limited)
	}
}

func TestAnUnknownArchitectureStartsNothing(t *testing.T) {
	b := new(builder)
	output := filepath.Join(t.TempDir(), "output")
	if err := Build(t.Context(), b.docker, http.DefaultClient, "riscv64", output); err == nil || len(b.asked) > 0 {
		t.Errorf("the error is %v, and Docker was asked %v", err, b.asked)
	}
}
