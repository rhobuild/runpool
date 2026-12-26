// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package credential has what a credential of GitHub is, and reads the file
// that holds the secret of one. A secret is read when it is used, and goes to
// whoever asked for it and to nowhere else.
package credential

import "github.com/rhobuild/runpool/v2/internal/secret"

// Secret is the material one credential names, resolved. Exactly one of
// its members is set, which is the same thing the credential's type says
// — carried as a value so a caller branches on what it holds rather than
// on a string it has to interpret.
type Secret struct {
	// Token authenticates as the person who minted it.
	Token secret.Text
	// App authenticates as an installation of a GitHub App. Nil unless
	// the credential is one.
	App *AppKey
}

// AppKey is a GitHub App installation's identity and its private key. The
// ids are not secret and the key is; they travel together because the
// provider client cannot mint an installation token without all three.
type AppKey struct {
	ClientID       string
	InstallationID int64
	PrivateKey     secret.Text
}
