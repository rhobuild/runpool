// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package evidence keeps what the contracts saw of GitHub. Anybody may read the files of a
// public run, and GitHub hides nothing in them, so none is written that has a secret.
package evidence

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// shapes are those of what lets its bearer act on GitHub: the tokens, what is signed,
// which begins as every document in base64 does, and a key.
var shapes = regexp.MustCompile(`gh[a-z]_[A-Za-z0-9_.-]{20,}|github_pat_[A-Za-z0-9_]{20,}|eyJ[A-Za-z0-9_-]{16,}|PRIVATE KEY-----`)

// Folder is where the evidence goes, with the secrets of the call.
type Folder struct {
	Path    string // made with the first file
	Secrets []secret.Text
}

// Keep writes what was seen as a document of JSON, and nothing when it has a secret.
func (f Folder) Keep(name string, seen any) error {
	document, err := json.MarshalIndent(seen, "", "  ")
	if err != nil {
		return fmt.Errorf("the evidence %s: %w", name, err)
	}
	if shapes.Match(document) || f.leaks(document) {
		return fmt.Errorf("the evidence %s has a credential, so it is not kept", name)
	}
	return errors.Join(os.MkdirAll(f.Path, 0o755), atomicfile.Replace(filepath.Join(f.Path, name), document, 0o644, -1, -1))
}

// leaks says whether a document has one of the secrets, in the form in which JSON writes it.
func (f Folder) leaks(document []byte) bool {
	return slices.ContainsFunc(f.Secrets, func(one secret.Text) bool {
		written, err := json.Marshal(one.Reveal())
		return err != nil || !one.IsZero() && bytes.Contains(document, written[1:len(written)-1]) // without its quotes
	})
}
