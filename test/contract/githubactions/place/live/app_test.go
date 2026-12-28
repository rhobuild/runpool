// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live_test

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/live"
)

// The programs that a suite starts inherit its environment, and none of them has a
// use for the key.
func TestTheKeyLeavesTheEnvironment(t *testing.T) {
	for name, test := range map[string]struct {
		app, key string
		given    bool
	}{"both": {"an app", "a key", true}, "no key": {"an app", "", false}, "no app": {"", "a key", false}} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(live.AppName, test.app)
			t.Setenv(live.KeyName, test.key)
			app, err := live.Given()
			if test.given && (err != nil || app.ID != test.app || app.Key.IsZero()) || !test.given && !errors.Is(err, live.ErrNoApp) {
				t.Errorf("it gave %+v and %v", app, err)
			}
			if key, there := os.LookupEnv(live.KeyName); test.given && there {
				t.Errorf("the environment still has a key of %d bytes", len(key))
			}
		})
	}
}

// GitHub knows the App by its key, and a key that cannot be read is told before anything
// is asked, with nothing of it.
func TestAnAppIsKnownByItsKey(t *testing.T) {
	bubble(t, func(g *github) {
		private, err := key()
		if err != nil {
			g.Fatal(err)
		}
		g.Install(simulator.App{ClientID: "the-app", Installation: 5, Account: "acme", Key: &private.PublicKey})
		h := &http.Client{Transport: httptest.NewTestServer(g, g).Client().Transport}
		written := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(private)}))
		app, err := live.App{ID: "the-app", Key: secret.Hide(written)}.REST(h)
		if err != nil {
			g.Fatal(err)
		}
		if token, err := app.Token(g.Context()); err != nil || token.IsZero() {
			g.Errorf("the App was given no token, %v", err)
		}
		cut := strings.Join(strings.Split(written, "\n")[5:], "\n")
		for _, one := range []string{"not a key", cut, strings.Replace(written, "MII", "MIX", 1)} {
			if app, err := (live.App{ID: "the-app", Key: secret.Hide(one)}).REST(h); err == nil || app != nil || strings.Contains(err.Error(), one) {
				g.Errorf("a key that is none gave an App, %v", err)
			}
		}
	})
}
