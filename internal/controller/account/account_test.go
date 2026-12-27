// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package account

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

const (
	app = "https://github.com/acme/app"
	web = "https://github.com/acme/web"

	subsystem = "part-of-the-test"
)

// world is a GitHub, a folder of secrets and the accounts that use both. Its credential named
// token has the file token, and login the file password.
type world struct {
	*Accounts
	t      *testing.T
	github *simulator.GitHub
	via    http.RoundTripper
	folder string
	reads  atomic.Int64 // of the files, by all
	log    bytes.Buffer // to be read once nothing goes on
}

func newWorld(t *testing.T, more ...config.Credential) *world {
	w := &world{t: t, github: simulator.New(simulator.Measured()), folder: t.TempDir()}
	w.via = w.github.Transport(t)
	w.open(append(more,
		config.Credential{Name: "token", GitHubTokenFile: w.file("token")},
		config.Credential{Name: "login", Registry: config.Registry{Username: "a-user", PasswordFile: w.file("password")}})...)
	return w
}

// open makes the accounts. Others may read their files, since a system may not say whether they
// do, and the log begins after the warning of it.
func (w *world) open(from ...config.Credential) {
	for i := range from {
		from[i].UnsafeFilePermissions = true
	}
	w.Accounts = New(from, subsystem, w.via, slog.New(slog.NewTextHandler(&w.log, nil)))
	w.logged()
	w.t.Cleanup(w.Close)
	for _, one := range w.named {
		read := one.read
		one.read = func(path string, othersMayRead bool) (secret.Text, error) {
			w.reads.Add(1)
			return read(path, othersMayRead)
		}
	}
}

// reading has the file of a credential read by a function that is given how it is read.
func (w *world) reading(name string, by func(read func() (secret.Text, error)) (secret.Text, error)) {
	one := w.named[name]
	read := one.read
	one.read = func(path string, othersMayRead bool) (secret.Text, error) {
		return by(func() (secret.Text, error) { return read(path, othersMayRead) })
	}
}

func (w *world) file(name string) string { return filepath.Join(w.folder, name) }

func (w *world) write(name, text string) {
	w.t.Helper()
	if err := os.WriteFile(w.file(name), []byte(text), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

// client is one that has to be there.
func (w *world) client(name, url string) *githubactions.Client {
	w.t.Helper()
	got, err := w.Client(w.t.Context(), name, url)
	if err != nil {
		w.t.Fatalf("there is no client of %s for %s: %v", name, url, err)
	}
	return got
}

// asks has the Actions service answer, for which GitHub gives a token of an hour.
func (w *world) asks(c *githubactions.Client) error {
	_, err := c.RunnerGroupID(w.t.Context(), "")
	return err
}

// refused tells that GitHub refused a client or, with none, that a registry refused a login.
func (w *world) refused(name string, by *githubactions.Client) {
	w.t.Helper()
	err := fmt.Errorf("a question of the test: %w", githubactions.ErrRefused)
	if told := w.Heard(name, by, err); !errors.Is(told, githubactions.ErrRefused) {
		w.t.Errorf("a refusal is told as %v", told)
	}
}

// serves fails the test unless GitHub answers.
func (w *world) serves(c *githubactions.Client, what string) {
	w.t.Helper()
	if err := w.asks(c); err != nil {
		w.t.Fatalf("%s: %v", what, err)
	}
}

// logged is what the log has by now, of which the next call has no more.
func (w *world) logged() string {
	synctest.Wait()
	defer w.log.Reset()
	return w.log.String()
}

func pass(d time.Duration) { <-time.After(d) }

// keyOfApp makes a key as GitHub hands it to an App.
func keyOfApp(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	made, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return made, string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(made)}))
}

// TestTwoTargetsShareTheirCredential: they have one secret, and a client each, since a client is
// of one address.
func TestTwoTargetsShareTheirCredential(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.write("token", simulator.Token+"\n")
		first, second := w.client("token", app), w.client("token", web)
		if first == second {
			t.Error("two targets have one client, which asks about one of them")
		}
		w.serves(first, "the first target")
		w.serves(second, "the second target")
		if again := w.client("token", "https://GitHub.com/Acme/App/"); again != first {
			t.Error("another spelling of an address has another client")
		}
		server := w.client("token", "https://github.example.com/acme/app")
		if server == first {
			t.Error("two servers have one client")
		}
		w.serves(server, "a server of its own")
		if w.client("token", "https://github.com/acme") == w.client("token", "https://github.com/enterprises/acme") {
			t.Error("an organization and an enterprise of one name have one client")
		}
		if n := w.reads.Load(); n != 1 {
			t.Errorf("the file was read %d times; want once", n)
		}
	})
}

// TestOneKeyServesTwoInstallations: the credentials share the file alone.
func TestOneKeyServesTwoInstallations(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		private, text := keyOfApp(t)
		w.write("key", text)
		var both []config.Credential
		for name, id := range map[string]int64{"acme": 41, "umbrella": 42} {
			w.github.Install(simulator.App{ClientID: "Iv1.app", Installation: id, Account: name, Key: &private.PublicKey})
			both = append(both, config.Credential{Name: name,
				GitHubApp: config.GitHubApp{ClientID: "Iv1.app", InstallationID: id, PrivateKeyFile: w.file("key")}})
		}
		w.open(both...)
		other := w.client("umbrella", "https://github.com/umbrella/app")
		w.serves(w.client("acme", app), "the installation at acme")
		w.serves(other, "the installation at umbrella")

		private, text = keyOfApp(t)
		w.github.Install(simulator.App{ClientID: "Iv1.app", Installation: 41, Account: "acme", Key: &private.PublicKey})
		w.write("key", text)
		w.refused("acme", w.client("acme", app))
		pass(5 * time.Second)
		w.serves(w.client("acme", app), "the installation with a new key")
		if w.client("umbrella", "https://github.com/umbrella/app") != other {
			t.Error("the refusal of one credential ended the client of another one")
		}
	})
}

// TestEachCredentialGoesWhereItIsOf: a secret of GitHub never goes to a registry, nor the
// other way round, and nobody opens a file to say so.
func TestEachCredentialGoesWhereItIsOf(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.write("password", "a password\n")
		for name, says := range map[string]string{"login": "of a registry", "nobody": "no credential"} {
			if _, err := w.Client(t.Context(), name, app); err == nil || !strings.Contains(err.Error(), says) {
				t.Errorf("a client of %s: %v; want that it is %s", name, err, says)
			}
		}
		for name, says := range map[string]string{"token": "of GitHub", "nobody": "no credential"} {
			if _, err := w.Login(t.Context(), name, "ghcr.io"); err == nil || !strings.Contains(err.Error(), says) {
				t.Errorf("a login of %s: %v; want that it is %s", name, err, says)
			}
		}
		if _, err := w.Client(t.Context(), "token", "https://github.com"); err == nil {
			t.Error("an address that names no target has a client")
		}
		w.refused("nobody", nil)
		if n := w.reads.Load(); n != 0 {
			t.Errorf("%d files were read for nobody", n)
		}

		login := func(password string) {
			t.Helper()
			got, err := w.Login(t.Context(), "login", "ghcr.io")
			if err != nil {
				t.Fatal(err)
			}
			if got.Registry != "ghcr.io" || !got.User.Equal(secret.Hide("a-user")) || !got.Password.Equal(secret.Hide(password)) {
				t.Errorf("the login is not the one of ghcr.io with the user and the password %q", password)
			}
		}
		login("a password")
		w.write("password", "another password")
		pass(time.Hour)
		if told := w.Heard("login", nil, nil); told != nil {
			t.Errorf("a pull that went well is told as %v", told)
		}
		login("a password")
		if told := w.Heard("login", nil, errors.New("it is not there")); told == nil || told.Error() != "it is not there" {
			t.Errorf("the error of a pull is told as %v", told)
		}
		login("another password")
	})
}

// TestAPauseIsThereBeforeItsSecret, for every name, and stays when the secret changes: GitHub
// counts the requests of a user, whichever token asks.
func TestAPauseIsThereBeforeItsSecret(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		hold := w.Hold("token")
		hold.Heard(&runners.Limited{For: 10 * time.Minute, Err: errors.New("limited")})
		w.write("token", "a-revoked-token")
		revoked := w.client("token", app)
		w.write("token", simulator.Token)
		w.refused("token", revoked)
		pass(5 * time.Second)
		w.client("token", app)
		if again := w.Hold("token"); again != hold || time.Until(again.Until()) <= 0 {
			t.Error("the pause of a credential did not last until its end")
		}
		one, other := w.Hold("nobody"), w.Hold("nobody")
		if one == nil || other == nil || one == other {
			t.Errorf("a name that is unknown has the pauses %p and %p; want one of its own each time", one, other)
		}
	})
}

// TestAPauseIsOfWhomGitHubCounts: it counts the user of a token, and an App at each installation,
// by whichever name, permission or key.
func TestAPauseIsOfWhomGitHubCounts(t *testing.T) {
	installed := func(name string, id int64, key string) config.Credential {
		return config.Credential{Name: name, GitHubApp: config.GitHubApp{ClientID: "Iv1.app", InstallationID: id, PrivateKeyFile: key}}
	}
	a := New([]config.Credential{
		{Name: "token", GitHubTokenFile: "/run/token"}, {Name: "same token", GitHubTokenFile: "/run/token", UnsafeFilePermissions: true},
		{Name: "another token", GitHubTokenFile: "/run/another"},
		installed("app", 41, "/run/key"), installed("another key", 41, "/run/next"), installed("another installation", 42, "/run/key"),
	}, subsystem, nil, slog.New(slog.DiscardHandler))
	for name, one := range map[string]struct {
		of   string
		same bool
	}{
		"same token": {"token", true}, "another token": {"token", false}, "app": {"token", false},
		"another key": {"app", true}, "another installation": {"app", false},
	} {
		if same := a.Hold(name) == a.Hold(one.of); same != one.same {
			t.Errorf("%s and %s have one pause: %v; want %v", name, one.of, same, one.same)
		}
	}
}

// TestAClosedAccountServesNobody, and leaves no connection, whichever client opened it.
func TestAClosedAccountServesNobody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.write("token", simulator.Token)
		w.write("password", "a password")
		first := w.client("token", app)
		w.serves(first, "the first target")
		w.serves(w.client("token", web), "the second target")
		if _, err := w.Login(t.Context(), "login", "ghcr.io"); err != nil {
			t.Fatal(err)
		}
		w.Close() // once more when the test ends
		synctest.Wait()
		if n := w.github.Connections(); n != 0 {
			t.Errorf("%d connections are open after the end", n)
		}
		reads := w.reads.Load()
		w.refused("token", first)
		pass(time.Hour)
		if _, err := w.Client(t.Context(), "token", app); !errors.Is(err, errClosed) {
			t.Errorf("a client after the end: %v", err)
		}
		if got, err := w.Login(t.Context(), "login", "ghcr.io"); !errors.Is(err, errClosed) || got != nil {
			t.Errorf("a login after the end: %v", err)
		}
		if synctest.Wait(); w.reads.Load() != reads {
			t.Error("a file was read after the end")
		}
	})
}
