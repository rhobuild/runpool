// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"errors"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// Check refuses a credential by which nothing can be asked, whatever GitHub thinks of it: one
// that is empty or incomplete, a private key that is none, and a token with a sign that none has.
func Check(used credential.Secret) error {
	if used.App != nil {
		_, err := newInstallation(used.App)
		return err
	}
	return sendable(used.Token)
}

// sendable refuses what no token has, as a file of two lines gives it. A request with a line
// break never leaves, so it would fail as one that GitHub did not answer, and nobody would look
// for the fault in the credential.
func sendable(token secret.Text) error {
	text := token.Reveal()
	if text == "" {
		return errors.New("invalid credentials: there is no token")
	}
	if strings.ContainsFunc(text, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return errors.New("invalid credentials: the token has a space, a line break or another sign that no token has")
	}
	return nil
}
