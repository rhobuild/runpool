// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator_test

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

func TestAWrongTokenIsRefused(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		if _, err := w.client(repository).RunnerGroupID(w.Context(), ""); err != nil {
			t.Fatalf("the known token was refused: %v", err)
		}
		wrong := w.clientWith(repository, credential.Secret{Token: secret.Hide("another")})
		if _, err := wrong.RunnerGroupID(w.Context(), ""); err == nil {
			t.Error("a token that GitHub never gave was accepted")
		}
		status, body := w.ask("Bearer another", http.MethodPost, api+"/repos/acme/app/actions/runners/registration-token", nil)
		if status != http.StatusUnauthorized || text(body["message"]) != "Bad credentials" {
			t.Errorf("answer = %d %v; want 401 and Bad credentials", status, body)
		}
	})
}

// A secret serves for what it was given for: its address, its use.
func TestASecretServesForItsOwnUse(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		_, registration := w.ask("Bearer "+simulator.Token, http.MethodPost, api+"/orgs/acme/actions/runners/registration-token", nil)
		s := w.service(repository)
		_, set := s.make(1, "linux")
		_, session := s.ask(http.MethodPost, sets+"/1/sessions", map[string]any{"ownerName": "test"})
		queue := text(session["messageQueueUrl"])
		if set["id"] != 1.0 || queue == "" {
			t.Fatalf("set = %v, session = %v", set, session)
		}
		for name, ask := range map[string]func() int{
			"a registration for another address": func() int {
				status, _ := w.ask("RemoteAuth "+text(registration["token"]), http.MethodPost, api+"/actions/runner-registration",
					map[string]any{"url": "https://github.com/acme/app"})
				return status
			},
			"the token of the service, for the queue": func() int {
				status, _ := w.ask("Bearer "+s.token, http.MethodDelete, queue+"/1", nil)
				return status
			},
			"the token of the queue, for the service": func() int {
				status, _ := w.ask("Bearer "+text(session["messageQueueAccessToken"]), http.MethodGet, sets+"/1", nil)
				return status
			},
		} {
			if status := ask(); status != http.StatusUnauthorized {
				t.Errorf("%s: status = %d; want 401", name, status)
			}
		}
	})
}

func TestAnAppIsKnownByItsKey(t *testing.T) {
	key, other := rsaKey(t), rsaKey(t)
	bubble(t, nil, func(t *testing.T, w *world) {
		w.Install(simulator.App{ClientID: "Iv1.app", Installation: 42, Account: owner, Key: &key.PublicKey})
		for name, c := range map[string]struct {
			app   credential.AppKey
			known bool
		}{
			"the App":              {credential.AppKey{ClientID: "Iv1.app", InstallationID: 42, PrivateKey: written(key)}, true},
			"another key":          {credential.AppKey{ClientID: "Iv1.app", InstallationID: 42, PrivateKey: written(other)}, false},
			"another App":          {credential.AppKey{ClientID: "Iv1.other", InstallationID: 42, PrivateKey: written(key)}, false},
			"another installation": {credential.AppKey{ClientID: "Iv1.app", InstallationID: 43, PrivateKey: written(key)}, false},
		} {
			_, err := w.clientWith(owner, credential.Secret{App: &c.app}).RunnerGroupID(w.Context(), "")
			if known := err == nil; known != c.known {
				t.Errorf("%s: %v; want known = %t", name, err, c.known)
			}
		}
		for name, c := range map[string]struct {
			from, until time.Duration
			want        int
		}{
			"a token of now":           {-time.Minute, 8 * time.Minute, http.StatusCreated},
			"one that has not begun":   {time.Minute, 8 * time.Minute, http.StatusUnauthorized},
			"one that ended":           {-9 * time.Minute, -time.Minute, http.StatusUnauthorized},
			"one of more than ten min": {-time.Minute, 11 * time.Minute, http.StatusUnauthorized},
		} {
			status, _ := w.ask("Bearer "+signed(t, key, c.from, c.until), http.MethodPost, api+"/app/installations/42/access_tokens", nil)
			if status != c.want {
				t.Errorf("%s: status = %d; want %d", name, status, c.want)
			}
		}
	})
}

// signed is a web token of the App that serves from one time until another,
// each counted from now.
func signed(t *testing.T, key *rsa.PrivateKey, from, until time.Duration) string {
	t.Helper()
	part := base64.RawURLEncoding.EncodeToString
	token := part([]byte(`{"alg":"RS256"}`)) + "." + part(fmt.Appendf(nil, `{"iss":"Iv1.app","iat":%d,"exp":%d}`,
		time.Now().Add(from).Unix(), time.Now().Add(until).Unix()))
	digest := sha256.Sum256([]byte(token))
	mac, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return token + "." + part(mac)
}

// An App reaches the organization where it is installed and the repositories of
// that one, and nothing else.
func TestAnAppServesItsOwnAccount(t *testing.T) {
	key := rsaKey(t)
	bubble(t, nil, func(t *testing.T, w *world) {
		w.Install(simulator.App{ClientID: "Iv1.app", Installation: 42, Account: "Acme", Key: &key.PublicKey})
		app := credential.AppKey{ClientID: "Iv1.app", InstallationID: 42, PrivateKey: written(key)}
		for address, reached := range map[string]bool{
			"acme": true, "acme/app": true, "acmeother": false, "other/app": false, "enterprises/acme": false,
		} {
			_, err := w.clientWith(address, credential.Secret{App: &app}).RunnerGroupID(w.Context(), "")
			if (err == nil) != reached {
				t.Errorf("%s: %v; want it reached = %t", address, err, reached)
			}
		}
	})
}

func rsaKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func written(key *rsa.PrivateKey) secret.Text {
	return secret.Hide(string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})))
}

// The token of the service ends when it says, and the client asks for another
// a minute before, so that a long day meets no refusal.
func TestTheTokenOfTheServiceEnds(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		s, c := w.service(repository), w.client(repository)
		read := func() int {
			status, _ := s.ask(http.MethodGet, sets+"?runnerGroupId=1", nil)
			return status
		}
		w.pass(simulator.Measured().TenantLife - 2*time.Second)
		if status := read(); status != http.StatusOK {
			t.Errorf("before its end: status = %d; want 200", status)
		}
		w.pass(2 * time.Second)
		if status := read(); status != http.StatusUnauthorized {
			t.Errorf("after its end: status = %d; want 401", status)
		}
		for range 6 {
			if _, err := c.RunnerGroupID(w.Context(), ""); err != nil {
				t.Fatalf("the client met the end of its token: %v", err)
			}
			w.pass(29 * time.Minute)
		}
	})
}

// A token that GitHub ends before its time is refused until the client asks for
// another, which it does by the time that the token says.
func TestATokenOfTheServiceMayEndBeforeItsTime(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		c := w.client(repository)
		ask := func(c *githubactions.Client) error { _, err := c.RunnerGroupID(w.Context(), ""); return err }
		if err := ask(c); err != nil {
			t.Fatal(err)
		}
		w.ExpireTenant()
		if err := ask(c); err == nil {
			t.Error("the ended token was accepted")
		}
		w.pass(simulator.Measured().TenantLife)
		if err := ask(c); err != nil {
			t.Errorf("a new token was refused: %v", err)
		}
	})
}
