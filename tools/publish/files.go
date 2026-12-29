// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// file is one of those that a release gives.
type file struct {
	name, path string
	digest     string // as sha256:DIGEST, which is how GitHub writes it
	size       int64
}

// kept are names that GitHub leaves as they are. It changes others when it takes the
// file, two dots in a row too, and the release would then lack the one that was asked for.
var kept = regexp.MustCompile(`^[A-Za-z0-9](\.?[A-Za-z0-9_-])*$`)

// filesOf reads the folder of the files, in the order of their names.
func filesOf(folder string) ([]file, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("the folder %s is empty, and a release has files", folder)
	}
	var all []file
	for _, one := range entries {
		name := filepath.Join(folder, one.Name())
		if !one.Type().IsRegular() {
			return nil, fmt.Errorf("%s is no file, and a release takes nothing else", name)
		}
		if !kept.MatchString(one.Name()) {
			return nil, fmt.Errorf("GitHub would change the name of %s. Use letters, digits, _ and -, with single dots between them", name)
		}
		f, err := summed(name)
		if err != nil {
			return nil, err
		}
		if f.size == 0 {
			return nil, fmt.Errorf("%s is empty, and GitHub takes no such file", name)
		}
		all = append(all, f)
	}
	return all, nil
}

func summed(name string) (f file, err error) {
	from, err := os.Open(name)
	if err != nil {
		return file{}, err
	}
	defer func() { err = errors.Join(err, from.Close()) }()
	sum := sha256.New()
	size, err := io.Copy(sum, from)
	return file{name: filepath.Base(name), path: name, digest: "sha256:" + hex.EncodeToString(sum.Sum(nil)), size: size}, err
}
