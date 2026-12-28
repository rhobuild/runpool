// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package target_test

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/door"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/target"
)

var key = sync.OnceValues(func() (*rsa.PrivateKey, error) { return rsa.GenerateKey(rand.Reader, 2048) })

// asked is what a token is asked for.
type asked struct {
	Repositories []string          `json:"repositories"`
	Permissions  map[string]string `json:"permissions"`
}

// github is a GitHub that knows one App by its key, installed in acme, and numbers the
// tokens that it makes.
type github struct {
	*testing.T
	private *rsa.PrivateKey
	broken  int  // the number of the token that it refuses
	keeps   bool // it ends no token

	given   []asked
	revoked []string // the token of each call that asked for the end of one
}

func newGitHub(t *testing.T) *github {
	t.Helper()
	private, err := key()
	if err != nil {
		t.Fatal(err)
	}
	return &github{T: t, private: private}
}

// run gives a contract the target of the environment of the test, as it has it behind the door.
func (g *github) run(contract func(*target.Target, error)) error {
	g.Helper()
	g.Setenv(door.Mark, "yes")
	code, err := target.Run(g.Context(), httptest.NewTestServer(g, g).Client(), func(of *target.Target, err error) int {
		contract(of, err)
		return 7
	})
	if code != 7 {
		g.Errorf("it ended with %d, and the contracts with 7", code)
	}
	return err
}

// refused gives the error of an environment that has no whole target.
func (g *github) refused() (why error) {
	g.Helper()
	if err := g.run(func(_ *target.Target, err error) { why = err }); err != nil {
		g.Error(err)
	}
	if why == nil {
		g.Fatal("the contracts run")
	}
	return why
}

func (g *github) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if strings.HasPrefix(r.URL.Path, "/app/") && !g.signed(bearer) {
		g.Errorf("%s is asked by another App", r.URL)
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /app/installations":
		fmt.Fprint(w, `[{"id":5,"account":{"id":90210077,"login":"acme"}}]`)
	case "GET /installation/repositories":
		fmt.Fprint(w, `{"total_count":3,"repositories":[{"id":90210083,"full_name":"acme/app-c"},{"id":90210082,"full_name":"acme/app-b"},{"id":90210081,"full_name":"acme/app-a"}]}`)
	case "POST /app/installations/5/access_tokens":
		var one asked // stays empty for the token that finds the place
		if err := json.NewDecoder(r.Body).Decode(&one); err != nil && !errors.Is(err, io.EOF) {
			g.Error(err)
		}
		g.given = append(g.given, one)
		if len(g.given) == g.broken {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"token":"token-%d"}`, len(g.given))
	case "GET /repos/acme/app-a/actions/runs/42":
		fmt.Fprintf(w, `{"status":%q}`, bearer)
	case "DELETE /installation/token":
		g.revoked = append(g.revoked, bearer)
		if g.keeps {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		g.Errorf("nobody has to ask %s %s", r.Method, r.URL)
	}
}

// signed says that the App of the environment made the token, with its key.
func (g *github) signed(token string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}
	claims, err := base64.RawURLEncoding.DecodeString(parts[1])
	signature, unread := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	return err == nil && unread == nil && strings.Contains(string(claims), `"an-app"`) &&
		rsa.VerifyPKCS1v15(&g.private.PublicKey, crypto.SHA256, sum[:], signature) == nil
}
