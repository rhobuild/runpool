// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package evidence keeps what the contracts saw of GitHub. Anybody may read the files of a
// public run, and GitHub hides nothing in them, so none is written that has a secret, and none
// says which organization it saw.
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

// values are the texts and the numbers of a document of JSON.
var values = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|-?[0-9][0-9.eE+-]*`)

// Folder is where the evidence goes. It tells its path to nobody, so that Keep is the one way
// to write there.
type Folder struct {
	path    string
	public  func(string) string
	secrets []secret.Text
}

// In is the folder of a path, which is made with the first file. public takes out of a text
// what anybody may not read, and no file has one of the secrets of the call.
func In(path string, public func(string) string, secrets ...secret.Text) Folder {
	return Folder{path, public, secrets}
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
	var unread error
	document = values.ReplaceAllFunc(document, func(one []byte) []byte {
		shown, err := f.shown(one)
		unread = errors.Join(unread, err)
		return shown
	})
	if unread != nil {
		return fmt.Errorf("the evidence %s: %w", name, unread)
	}
	return errors.Join(os.MkdirAll(f.path, 0o755), atomicfile.Replace(filepath.Join(f.path, f.public(name)), document, 0o644, -1, -1))
}

// shown is a value of a document as anybody may read it. Each one is read by itself: what is
// taken out of the document as a whole could take the end of a text with it.
func (f Folder) shown(one []byte) ([]byte, error) {
	var value any
	reads := json.NewDecoder(bytes.NewReader(one))
	reads.UseNumber() // or a long one would be another
	if err := reads.Decode(&value); err != nil {
		return nil, err
	}
	text := fmt.Sprint(value)
	public := f.public(text)
	if public == text {
		return one, nil
	}
	return json.Marshal(public)
}

// leaks says whether a document has one of the secrets, in the form in which JSON writes it.
func (f Folder) leaks(document []byte) bool {
	return slices.ContainsFunc(f.secrets, func(one secret.Text) bool {
		written, err := json.Marshal(one.Reveal())
		return err != nil || !one.IsZero() && bytes.Contains(document, written[1:len(written)-1]) // without its quotes
	})
}
