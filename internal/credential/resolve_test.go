// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package credential

import (
	"testing"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestResolveRefusesATypeThatItDoesNotKnow: a type that is added to the
// configuration alone must not be read as a token.
func TestResolveRefusesATypeThatItDoesNotKnow(t *testing.T) {
	environ := func(string) string { return "a-secret" }
	c := config.Credential{ID: "c", Type: "vault", TokenEnv: "A_TOKEN"}
	if got, err := Resolve(environ, c); err == nil || !got.Token.IsZero() {
		t.Errorf("a type that nobody knows was resolved: %v", err)
	}
	c.Type = ""
	if got, err := Resolve(environ, c); err != nil || !got.Token.Equal(secret.Hide("a-secret")) {
		t.Errorf("an unset type is not a token: %v", err)
	}
}
