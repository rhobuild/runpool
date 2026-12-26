// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/assignment"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/legacy/store"
)

// TestEachCommandGivesUpOnAnEngineThatIsSilent: a person waits at the other end
// of a command, or a platform that asks whether the program is well.
func TestEachCommandGivesUpOnAnEngineThatIsSilent(t *testing.T) {
	for command, limit := range map[string]time.Duration{
		"cleanup":                      5 * time.Minute,
		"uninstall":                    10 * time.Minute,
		"gc":                           5 * time.Minute,
		"status":                       30 * time.Second,
		"doctor":                       2 * time.Minute,
		"healthcheck --mode readiness": 15 * time.Second,
	} {
		t.Run(command, func(t *testing.T) {
			stateOfAnInstance(t)
			configured(t)
			silent := false
			replace(t, &openEngine, func(ctx context.Context) (*docker.Client, error) {
				silent = true
				<-ctx.Done()
				return nil, ctx.Err()
			})
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				run(t, strings.Fields(command)...)
				if took := time.Since(start); !silent || took != limit {
					t.Errorf("it asked the engine: %t, and gave up after %s; want %s", silent, took, limit)
				}
			})
		})
	}
}

// replace gives a variable another value to the end of the test.
func replace[T any](t *testing.T, at *T, value T) {
	before := *at
	*at = value
	t.Cleanup(func() { *at = before })
}

// containersOf serves a daemon that holds one container for each lease, and
// gives the names of those that it is told to remove.
func containersOf(t *testing.T, instance string, leases ...assignment.LeaseID) (removed *[]string) {
	removed = new([]string)
	answer := func(lease assignment.LeaseID) map[string]any {
		labels := engine.Ownership{Instance: assignment.InstanceID(instance), Lease: lease,
			Kind: engine.KindContainer, Role: engine.RoleCapsule}.Labels()
		return map[string]any{"Id": lease, "Labels": labels, "Config": map[string]any{"Labels": labels}}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", "1.50")
		w.Header().Set("Content-Type", "application/json")
		var body any = map[string]any{}
		switch place := r.URL.Path; {
		case r.Method == http.MethodDelete:
			*removed = append(*removed, path.Base(place))
		case strings.HasSuffix(place, "/containers/json"):
			all := []any{}
			for _, lease := range leases {
				all = append(all, answer(lease))
			}
			body = all
		case strings.HasSuffix(place, "/json"):
			body = answer(assignment.LeaseID(path.Base(path.Dir(place))))
		case strings.HasSuffix(place, "/networks"):
			body = []any{}
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(server.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+server.Listener.Addr().String())
	return removed
}

// inState opens the state of the instance as a person's command does.
func inState(t *testing.T, do func(*store.Tx) error) {
	t.Helper()
	st, done, err := openForMaintenance(true)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if err := st.Tx(t.Context(), do); err != nil {
		t.Fatal(err)
	}
}

// TestCleanupTakesWhatNoJobUses, and only when it is told to.
func TestCleanupTakesWhatNoJobUses(t *testing.T) {
	instance := stateOfAnInstance(t)
	var live store.Lease
	inState(t, func(tx *store.Tx) error {
		bindings, err := tx.Bindings()
		if err != nil {
			return err
		}
		if _, err := tx.RecordDelivery(bindings[0].ID, "1", []assignment.WorkloadAssignment{{SourceWorkloadKey: "job"}},
			[]store.WorkloadRow{{SourceWorkloadKey: "job", TenantKey: "acme", ProjectKey: "app"}}); err != nil {
			return err
		}
		ready, err := tx.AllReadyAttempts(bindings[0].ID)
		if err != nil {
			return err
		}
		live, err = tx.LeaseAttempt(ready[0].ID, bindings[0].ID, "standard")
		return err
	})
	removed := containersOf(t, instance, live.ID, "gone")
	for _, test := range []struct {
		args []string
		want []string
	}{{[]string{"cleanup"}, nil}, {[]string{"cleanup", "--apply"}, []string{"gone"}}} {
		if code, _, stderr := run(t, test.args...); code != exitOK {
			t.Fatalf("%v ended with %d: %s", test.args, code, stderr)
		}
		if !slices.Equal(*removed, test.want) {
			t.Errorf("%v removed %v; want %v", test.args, *removed, test.want)
		}
	}
}

// configured gives the command the example of the deployment, with a credential
// that is there.
func configured(t *testing.T) {
	t.Helper()
	example, err := os.ReadFile(filepath.Join("..", "..", "..", "deploy", "compose", "config.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := regexp.MustCompile(`tokenFile: .*`).ReplaceAllString(string(example), "tokenEnv: A_TOKEN")
	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RUNPOOL_CONFIG_FILE", file)
	t.Setenv("A_TOKEN", "t0ken")
}

// oneScaleSet is GitHub with one scale set, which it removes or does not.
type oneScaleSet struct {
	id      int
	refuses error
	removed []int
}

func (g *oneScaleSet) ScaleSetByName(_ context.Context, _, name string) (githubactions.ScaleSet, bool, error) {
	return githubactions.ScaleSet{ID: g.id, Name: name}, true, nil
}

func (g *oneScaleSet) DeleteScaleSet(_ context.Context, id int) error {
	if g.refuses == nil {
		g.removed = append(g.removed, id)
	}
	return g.refuses
}

// TestUninstallForgetsNothingThatStaysAtGitHub: the records are the only place
// that says which scale sets are its own, and a later try needs them.
func TestUninstallForgetsNothingThatStaysAtGitHub(t *testing.T) {
	for name, test := range map[string]struct {
		github  oneScaleSet
		removed []int
	}{
		"GitHub removes it":                   {oneScaleSet{id: 42}, []int{42}},
		"GitHub refuses":                      {oneScaleSet{id: 42, refuses: errors.New("not now")}, nil},
		"another one has its name since then": {oneScaleSet{id: 43}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			instance := stateOfAnInstance(t)
			containersOf(t, instance)
			configured(t)
			inState(t, func(tx *store.Tx) error {
				bindings, err := tx.Bindings()
				if err != nil {
					return err
				}
				return tx.RecordGitHubBindingMetadata(bindings[0].ID, "repository", "https://github.com/example-company/app", "", "runpool-standard", 42)
			})
			github := test.github
			replace(t, &openGitHub, func(githubactions.ClientConfig) (scaleSets, error) { return &github, nil })

			code, _, stderr := run(t, "uninstall", "--confirm", instance, "--delete-scale-sets")
			if !slices.Equal(github.removed, test.removed) {
				t.Errorf("it removed %v at GitHub; want %v", github.removed, test.removed)
			}
			kept := 0
			inState(t, func(tx *store.Tx) error {
				bindings, err := tx.Bindings()
				kept = len(bindings)
				return err
			})
			if gone := len(test.removed) == 1; (code == exitOK) != gone || (kept == 0) != gone {
				t.Errorf("it ended with %d and keeps %d records: %s", code, kept, stderr)
			}
		})
	}
}
