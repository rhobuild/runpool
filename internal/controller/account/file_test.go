// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package account

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestASecretThatChangedIsTakenAtTheNextRefusal, and not before: the one of before serves.
func TestASecretThatChangedIsTakenAtTheNextRefusal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.write("token", "a-revoked-token")
		first := w.client("token", app)
		if err := w.asks(first); !errors.Is(err, githubactions.ErrRefused) {
			t.Fatalf("a revoked token: %v", err)
		}
		w.write("token", simulator.Token+"\n")
		pass(time.Hour)
		if w.client("token", app) != first || w.reads.Load() != 1 {
			t.Errorf("the file was read %d times with no refusal", w.reads.Load())
		}
		if err := w.asks(first); err == nil {
			t.Fatal("the revoked token serves")
		}
		w.refused("token", first)
		next := w.client("token", app)
		if synctest.Wait(); w.github.Connections() != 0 {
			t.Error("the client that left has a connection still")
		}
		w.serves(next, "after the refusal")
		if said := w.logged(); strings.Count(said, "\n") != 1 || !strings.Contains(said, "credential=token") {
			t.Errorf("the log has %q; want one line that names the credential", said)
		}
	})
}

// TestAFileInTheMiddleOfAChangeStopsNobody: whoever has a client goes on with it, and is told
// once. The secret that the file has at last is taken, with no refusal more.
func TestAFileInTheMiddleOfAChangeStopsNobody(t *testing.T) {
	_, whole := keyOfApp(t)
	folder := func(w *world) {
		w.t.Helper()
		if err := errors.Join(os.Remove(w.file("token")), os.Mkdir(w.file("token"), 0o700)); err != nil {
			w.t.Fatal(err)
		}
	}
	written := func(text string) func(*world) { return func(w *world) { w.write("token", text) } }
	for _, test := range []struct {
		name string
		app  bool
		half func(*world)
	}{
		{"gone", false, func(w *world) {
			if err := os.Remove(w.file("token")); err != nil {
				w.t.Fatal(err)
			}
		}},
		{"empty", false, written("")},
		{"a line break alone", false, written("\n")},
		{"a folder", false, folder},
		{"more than any secret", false, written(strings.Repeat("x", 2<<20))},
		{"two lines", false, written("the-old-one\nthe-new-one\n")},
		{"half a key", true, written(whole[:len(whole)/2])},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				before, after := "the-one-of-before", simulator.Token
				if test.app {
					_, before = keyOfApp(t)
					after = whole
					w.open(config.Credential{Name: "token",
						GitHubApp: config.GitHubApp{ClientID: "Iv1.app", InstallationID: 41, PrivateKeyFile: w.file("token")}})
				}
				w.write("token", before)
				client := w.client("token", app)
				pass(time.Minute)
				test.half(w)
				w.refused("token", client)
				for range 5 {
					if again, err := w.Client(t.Context(), "token", app); err != nil || again != client {
						t.Fatalf("who had a client has %v; want the same one", err)
					}
					pass(5 * time.Second)
				}
				if said := w.logged(); strings.Count(said, "\n") != 1 || !strings.Contains(said, w.file("token")) {
					t.Errorf("the log has %q; want one line that names the file", said)
				}
				if err := os.RemoveAll(w.file("token")); err != nil {
					t.Fatal(err)
				}
				w.write("token", after)
				if w.client("token", app) == client {
					t.Error("the secret that came at last was not taken")
				}

				// Whoever begins in the middle has nothing to go on with, and is told why.
				w.logged()
				test.half(w)
				w.open(w.named["token"].Credential)
				_, err := w.Client(t.Context(), "token", app)
				if err == nil || !strings.Contains(err.Error(), w.file("token")) || !strings.Contains(err.Error(), "credential token") {
					t.Fatalf("whoever begins has %v; want the credential and its file named", err)
				}
				if said := w.logged(); said != "" {
					t.Errorf("the log has %q, though there is no secret to go on with", said)
				}
				if err := os.RemoveAll(w.file("token")); err != nil {
					t.Fatal(err)
				}
				w.write("token", after)
				pass(5 * time.Second)
				w.client("token", app)
			})
		})
	}
}

// TestHalfATokenIsNotTaken: it looks like a whole one, but for the file that goes on changing.
func TestHalfATokenIsNotTaken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.write("token", "the-one-of-before")
		client := w.client("token", app)
		pass(5 * time.Second)
		w.write("token", simulator.Token[:4])
		w.refused("token", client)
		go func() {
			pass(time.Second / 2)
			w.write("token", simulator.Token)
		}()
		if w.client("token", app) != client {
			t.Error("half a token took the place of a whole one")
		}
		pass(5 * time.Second)
		w.serves(w.client("token", app), "the whole token")
	})
}

// TestARefusalDuringAReadingCounts: that reading may have been over before the file changed.
func TestARefusalDuringAReadingCounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.write("token", "a-revoked-token")
		client := w.client("token", app)
		pass(5 * time.Second)
		w.reading("token", func(read func() (secret.Text, error)) (secret.Text, error) {
			defer pass(time.Second)
			return read()
		})
		w.refused("token", client)
		go func() {
			pass(time.Second / 2)
			w.write("token", simulator.Token)
			w.refused("token", client)
		}()
		if w.client("token", app) != client {
			t.Fatal("a client of a secret that nobody read yet")
		}
		pass(5 * time.Second)
		w.serves(w.client("token", app), "after the second refusal")
	})
}

// TestEachCredentialSaysWhoMayReadItsFile, also when two have the same one.
func TestEachCredentialSaysWhoMayReadItsFile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.write("token", simulator.Token)
		if err := os.Chmod(w.file("token"), 0o644); err != nil {
			t.Fatal(err)
		}
		w.open(config.Credential{Name: "any", GitHubTokenFile: w.file("token")}, config.Credential{Name: "none", GitHubTokenFile: w.file("token")})
		w.named["none"].UnsafeFilePermissions = false
		w.client("any", app)
		if _, err := w.Client(t.Context(), "none", app); err == nil {
			t.Error("a file that others may read was taken with no word on it")
		}
	})
}

// TestAnErrorHasNoSecret, nor has the log, nor whoever prints the accounts.
func TestAnErrorHasNoSecret(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.open(config.Credential{Name: "token", GitHubTokenFile: w.file("token")},
			config.Credential{Name: "key", GitHubApp: config.GitHubApp{ClientID: "Iv1.app", InstallationID: 41, PrivateKeyFile: w.file("key")}},
			config.Credential{Name: "login", Registry: config.Registry{Username: "a-user", PasswordFile: w.file("password")}})
		const mark = "MARKED"
		var said strings.Builder
		say := func(v any) {
			_, err := fmt.Fprintf(&said, "%v %+v %#v\n", v, v, v)
			if err != nil {
				t.Fatal(err)
			}
			if text, err := json.Marshal(v); err == nil {
				said.Write(text)
			}
		}
		for _, text := range []string{
			mark, "first\n" + mark, mark + "\x00", "https://" + mark + "@github.com", simulator.Token + "\n" + mark,
			"-----BEGIN RSA PRIVATE KEY-----\n" + mark + "\n-----END RSA PRIVATE KEY-----", "-----BEGIN " + mark + "-----",
		} {
			for _, name := range []string{"token", "key", "password"} {
				w.write(name, text)
			}
			for _, name := range []string{"token", "key"} {
				client, err := w.Client(t.Context(), name, app)
				if err == nil {
					err = w.asks(client)
					say(client)
				}
				say(err)
				say(w.Heard(name, client, githubactions.ErrRefused))
			}
			login, err := w.Login(t.Context(), "login", "ghcr.io")
			say(w.Heard("login", nil, githubactions.ErrRefused))
			say(login)
			say(err)
			pass(5 * time.Second)
			say(w.Accounts)
			for _, one := range w.named {
				say(one)
			}
		}
		if said.WriteString(w.logged()); strings.Contains(said.String(), mark) {
			t.Errorf("a secret was told:\n%s", said.String())
		}
	})
}
