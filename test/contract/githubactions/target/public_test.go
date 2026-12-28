// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package target_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/target"
)

// there is the variable that makes of this program the contracts, and has the address of the
// GitHub that they ask.
const there = "RUNPOOL_TEST_GITHUB"

func TestMain(m *testing.M) {
	at := os.Getenv(there)
	if at == "" {
		os.Exit(m.Run())
	}
	code, err := target.Run(context.Background(), &http.Client{Transport: to(at)}, tells)
	fmt.Println("it ended with", err)
	os.Exit(code)
}

// to carries each request to one address, whatever host it names.
type to string

func (at to) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = "http", string(at)
	return http.DefaultTransport.RoundTrip(r)
}

// tells is a contract that hides nothing by itself.
func tells(of *target.Target, err error) int {
	if err != nil {
		fmt.Println(err)
		return 3
	}
	fmt.Println("the key and the folder are", os.Getenv(itsKey), os.Getenv("RUNPOOL_CONTRACT_ARTIFACT_DIR"))
	fmt.Fprintf(os.Stderr, "%s is not %s, at %s/actions?id=1\n", of.RepositoryA, of.RepositoryB, of.Repository.URL)
	if err := of.Evidence.Keep("one.json", map[string]any{"a": of.RepositoryA, "b": of.RepositoryB, "by": 90210077}); err != nil {
		fmt.Println(err)
	}
	panic(of.Organization.URL + " and the repository 90210082")
}

// The place is private and the log and the evidence are not. A test says whatever helps, and
// nothing asks it to think of that.
func TestNothingThatTheContractsSayOrKeepLeadsToThePlace(t *testing.T) {
	g := newGitHub(t)
	folder := g.environment(nil)["RUNPOOL_CONTRACT_ARTIFACT_DIR"]
	server := httptest.NewServer(g)
	defer server.Close()
	contracts := exec.Command(os.Args[0])
	contracts.Env = append(os.Environ(), there+"="+strings.TrimPrefix(server.URL, "http://"))
	said, err := contracts.CombinedOutput()
	if contracts.ProcessState == nil || contracts.ProcessState.ExitCode() != 2 {
		t.Fatalf("the contracts ended with %v; want the 2 of a panic: %s", err, said)
	}
	kept, err := os.ReadFile(filepath.Join(folder, "one.json"))
	if err != nil {
		t.Fatal(err)
	}
	for what, test := range map[string]struct {
		text string
		has  []string
	}{
		"said": {string(said), []string{"the key and the folder are  \n", "(repository a) is not (repository b), at https://github.com/(repository a)/actions\n",
			"panic: https://github.com/(organization) and the repository (repository b)"}},
		"kept": {string(kept), []string{`"a": "(repository a)"`, `"b": "(repository b)"`, `"by": "(organization)"`}},
	} {
		for _, name := range []string{"acme", "app-a", "app-b", "902100"} {
			if strings.Contains(test.text, name) {
				t.Errorf("they %s %s in %s", what, name, test.text)
			}
		}
		for _, has := range test.has {
			if !strings.Contains(test.text, has) {
				t.Errorf("they %s no %q in %s", what, has, test.text)
			}
		}
	}
}
