// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package image

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
)

// Go gives the standard output of a go command.
type Go func(ctx context.Context, arguments ...string) ([]byte, error)

// texts are how the files begin, in capitals, that say under which terms a module
// is given. Each one travels with a program that has the module in it.
var texts = []string{"LICENSE", "LICENCE", "COPYING", "COPYRIGHT", "NOTICE", "PATENTS"}

// part is one of what a program is compiled from: a module of another author, or
// Go itself. Its texts go in a folder with its name.
type part struct{ name, folder string }

// Licences puts in a new folder the texts of all that some programs are compiled
// from: of Go, and of each module that Go wrote into one of them. So the folder has
// what the programs link, and not what go.mod names.
func Licences(ctx context.Context, run Go, programs []string, to string) error {
	parts, err := partsOf(ctx, run, programs)
	if err != nil {
		return err
	}
	if err := os.Mkdir(to, 0o755); err != nil {
		return err
	}
	for _, one := range parts {
		if err := one.copy(filepath.Join(to, filepath.FromSlash(one.name))); err != nil {
			return fmt.Errorf("the licence of %s: %w", one.name, err)
		}
	}
	return nil
}

// partsOf reads the programs, and asks Go where it keeps each part.
func partsOf(ctx context.Context, run Go, programs []string) ([]part, error) {
	goroot, err := run(ctx, "env", "GOROOT")
	if err != nil {
		return nil, err
	}
	all := []part{{name: "go", folder: strings.TrimSpace(string(goroot))}}
	var modules []string
	for _, program := range programs {
		info, err := buildinfo.ReadFile(program)
		if err != nil {
			return nil, err
		}
		for _, module := range info.Deps {
			if module.Replace != nil {
				return nil, fmt.Errorf("%s: %s is replaced, and this knows no licence of the other", program, module.Path)
			}
			modules = append(modules, module.Path+"@"+module.Version)
		}
	}
	slices.Sort(modules)
	modules = slices.Compact(modules)
	if len(modules) == 0 {
		return all, nil
	}
	said, err := run(ctx, append([]string{"mod", "download", "-json"}, modules...)...)
	if err != nil {
		return nil, err
	}
	for answers := json.NewDecoder(bytes.NewReader(said)); answers.More(); {
		var module struct{ Path, Version, Dir string }
		if err := answers.Decode(&module); err != nil {
			return nil, err
		}
		all = append(all, part{name: module.Path + "@" + module.Version, folder: module.Dir})
	}
	if len(all) != len(modules)+1 {
		return nil, fmt.Errorf("go knows %d of the %d modules", len(all)-1, len(modules))
	}
	return all, nil
}

// copy takes the texts of one part. A part with none is an error: nobody may give it
// to somebody else, or its text has a name that is not looked for.
func (p part) copy(to string) error {
	if p.folder == "" {
		return errors.New("go does not say where it is")
	}
	files, err := os.ReadDir(p.folder)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	found := 0
	for _, file := range files {
		name := strings.ToUpper(file.Name())
		if !file.Type().IsRegular() || path.Ext(name) == ".GO" ||
			!slices.ContainsFunc(texts, func(text string) bool { return strings.HasPrefix(name, text) }) {
			continue
		}
		content, err := os.ReadFile(filepath.Join(p.folder, file.Name()))
		if err != nil {
			return err
		}
		if err := atomicfile.Replace(filepath.Join(to, file.Name()), content, 0o644, -1, -1); err != nil {
			return err
		}
		found++
	}
	if found == 0 {
		return fmt.Errorf("%s has no text of one", p.folder)
	}
	return nil
}

// GoCommand is the go of this computer, with the settings that the programs were compiled
// with: they name the Go whose licence this takes. It brings no module that is not there
// by its sum in go.sum.
func GoCommand(settings ...string) Go {
	return func(ctx context.Context, arguments ...string) ([]byte, error) {
		command := exec.CommandContext(ctx, "go", arguments...)
		command.Env, command.Stderr = append(os.Environ(), settings...), os.Stderr
		return command.Output()
	}
}
