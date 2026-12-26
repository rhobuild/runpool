// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package credential

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/legacy/config"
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

// TestResolveAGitHubAppCredential: the key is the longest-lived secret a
// deployment holds, so it takes the same references and the same
// owner-only file rule a token does, and the ids travel with it because
// the provider cannot mint an installation token without all three.
func TestResolveAGitHubAppCredential(t *testing.T) {
	const pem = "-----BEGIN RSA PRIVATE KEY-----\nMIIB\nkey\n-----END RSA PRIVATE KEY-----"
	base := config.Credential{
		ID: "app", Type: config.CredentialTypeGitHubApp,
		ClientID: "Iv1.abc", InstallationID: 42,
	}

	t.Run("from the environment", func(t *testing.T) {
		c := base
		c.PrivateKeyEnv = "APP_KEY"
		got, err := Resolve(func(k string) string {
			if k == "APP_KEY" {
				return pem + "\n"
			}
			return ""
		}, c)
		if err != nil {
			t.Fatal(err)
		}
		if !got.Token.IsZero() {
			t.Error("an app credential resolved a token")
		}
		if got.App == nil || !got.App.PrivateKey.Equal(secret.Hide(pem)) {
			t.Fatalf("app = %+v; want the key with its surrounding whitespace trimmed", got.App)
		}
		if got.App.ClientID != "Iv1.abc" || got.App.InstallationID != 42 {
			t.Errorf("app identity = %+v", got.App)
		}
	})

	t.Run("from a file the owner alone can read", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "app.pem")
		if err := os.WriteFile(path, []byte(pem+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		c := base
		c.PrivateKeyFile = path
		got, err := Resolve(func(string) string { return "" }, c)
		if err != nil {
			t.Fatal(err)
		}
		if got.App == nil || !got.App.PrivateKey.Equal(secret.Hide(pem)) {
			t.Fatalf("app = %+v; want the multi-line key intact", got.App)
		}
	})

	t.Run("a key others can read is refused", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "app.pem")
		if err := os.WriteFile(path, []byte(pem), 0o644); err != nil {
			t.Fatal(err)
		}
		c := base
		c.PrivateKeyFile = path
		_, err := Resolve(func(string) string { return "" }, c)
		if err == nil {
			t.Fatal("a world-readable private key was accepted")
		}
		if !strings.Contains(err.Error(), "by group or other") {
			t.Errorf("error = %q", err)
		}
		if strings.Contains(err.Error(), "BEGIN") {
			t.Error("the error carries the key")
		}
	})

	t.Run("a key others can read is accepted only by explicit policy", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "app.pem")
		if err := os.WriteFile(path, []byte(pem), 0o644); err != nil {
			t.Fatal(err)
		}
		c := base
		c.PrivateKeyFile = path
		c.FilePermissions = config.CredentialFilePermissionsAllowWorldRead
		got, err := Resolve(func(string) string { return "" }, c)
		if err != nil {
			t.Fatal(err)
		}
		if got.App == nil || !got.App.PrivateKey.Equal(secret.Hide(pem)) {
			t.Fatalf("app = %+v; want the key", got.App)
		}
	})

	t.Run("an empty reference is refused", func(t *testing.T) {
		c := base
		c.PrivateKeyEnv = "APP_KEY"
		if _, err := Resolve(func(string) string { return "" }, c); err == nil {
			t.Fatal("an unset key variable was accepted")
		}
	})
}
