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

func TestTheProgramIsStatic(t *testing.T) {
	for _, test := range []struct {
		name    string
		content []byte
		taken   bool
	}{
		{"static", program(t, elf.EM_AARCH64, elf.PT_LOAD), true},
		{"of another architecture", program(t, elf.EM_X86_64, elf.PT_LOAD), false},
		{"asks for a loader", program(t, elf.EM_AARCH64, elf.PT_LOAD, elf.PT_INTERP), false},
		{"asks for libraries", program(t, elf.EM_AARCH64, elf.PT_LOAD, elf.PT_DYNAMIC), false},
	} {
		path := filepath.Join(t.TempDir(), "program")
		if err := os.WriteFile(path, test.content, 0o755); err != nil {
			t.Fatal(err)
		}
		// Its checksum is the recorded one, so that nothing else refuses it.
		err := judge(path, target{architecture: "arm64", machine: elf.EM_AARCH64, sha256: sumOf(test.content)})
		if (err == nil) != test.taken {
			t.Errorf("%s: the error is %v", test.name, err)
		}
	}
}

// builder is a Docker that notes what it is asked and leaves the files that
// are copied out of it.
type builder struct {
	asked   [][]string
	program []byte
	breaks  string // the word of a command that fails
	stop    func() // called at the first step of the build
}

func (b *builder) docker(ctx context.Context, arguments ...string) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	b.asked = append(b.asked, arguments)
	if b.stop != nil && arguments[0] == "exec" {
		b.stop()
	}
	if b.breaks != "" && slices.Contains(arguments, b.breaks) {
		return "", errors.New("it broke")
	}
	if arguments[0] == "cp" && strings.HasPrefix(arguments[1], "made:") {
		return "", os.WriteFile(arguments[2], b.program, 0o755)
	}
	return "made\n", nil
}

// amd64 is an architecture whose recorded program has this content.
func amd64(content []byte) target {
	return target{architecture: "amd64", image: "image", machine: elf.EM_X86_64, sha256: sumOf(content)}
}

func TestTheBuildHasNoNetworkAndLeavesNothing(t *testing.T) {
	right := program(t, elf.EM_X86_64, elf.PT_LOAD)
	for _, test := range []struct {
		name    string
		breaks  string
		program []byte
		stopped bool
		built   bool
	}{
		{name: "all goes well", program: right, built: true},
		{name: "a step breaks", breaks: "strip", program: right},
		{name: "the program is another one", program: program(t, elf.EM_X86_64, elf.PT_LOAD, elf.PT_NOTE)},
		{name: "the container stays", breaks: "rm", program: right},
		{name: "it is stopped", program: right, stopped: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			b := &builder{breaks: test.breaks, program: test.program}
			if test.stopped {
				b.stop = cancel
			}
			output := t.TempDir()
			if err := compile(ctx, b.docker, amd64(right), "archives", output); (err == nil) != test.built {
				t.Fatalf("the error is %v", err)
			}
			if started := strings.Join(b.asked[1], " "); !strings.HasPrefix(started, "run ") || !strings.Contains(started, "--network none") {
				t.Errorf("the build runs with %q", started)
			}
			if last := b.asked[len(b.asked)-1]; !slices.Equal(last, []string{"rm", "--force", "made"}) {
				t.Errorf("the container of the build is still there, after %q", last)
			}
			if !test.built {
				return
			}
			// What the image has of it: the names, and what its licences ask for.
			for _, name := range Names() {
				if to, err := os.Readlink(filepath.Join(output, name)); err != nil || to != Program {
					t.Errorf("%s points at %q, %v", name, to, err)
				}
			}
			for _, name := range []string{"NOTICE", "licences/musl", "licences/libmnl", "licences/libnftnl", "licences/iptables", "licences/gcc/copyright", "licences/gcc/GPL-3"} {
				if _, err := os.Stat(filepath.Join(output, name)); err != nil {
					t.Error(err)
				}
			}
		})
	}
}

// TestTheFolderIsThereWhenAllIsRight: what is found in it is delivered, so half
// of it, or what was there before, may not be.
func TestTheFolderIsThereWhenAllIsRight(t *testing.T) {
	right := program(t, elf.EM_X86_64, elf.PT_LOAD)
	source := made("part", "the archive")
	client := &http.Client{Transport: answers{source.URL: "the archive"}}
	output := filepath.Join(t.TempDir(), "linux", "tools")
	for _, test := range []struct {
		name   string
		breaks string
		built  bool
		left   int // in the folder of the output, after it
	}{
		{"a step breaks", "strip", false, 0},
		{"all goes well", "", true, 1},
		{"it is there already", "", false, 1},
	} {
		b := &builder{program: right, breaks: test.breaks}
		if err := build(t.Context(), b.docker, client, []Source{source}, amd64(right), output); (err == nil) != test.built {
			t.Errorf("%s: the error is %v", test.name, err)
		}
		if left, err := os.ReadDir(filepath.Dir(output)); err != nil || len(left) != test.left {
			t.Errorf("%s: %v is there, %v", test.name, left, err)
		}
	}
}
