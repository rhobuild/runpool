// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/disk"
	"github.com/rhobuild/runpool/v2/internal/doctor"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// withToken gives that configuration with a file for its token, which has this mode.
func withToken(t *testing.T, text string, mode os.FileMode) (config, token string) {
	t.Helper()
	token = filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("a-made-up-token"), mode); err != nil {
		t.Fatal(err)
	}
	return strings.Replace(text, "/run/token", token, 1), token
}

// refusing is a GitHub that takes no credential.
type refusing struct{ asked bool }

func (g *refusing) RoundTrip(*http.Request) (*http.Response, error) {
	g.asked = true
	answer := httptest.NewRecorder()
	answer.WriteHeader(http.StatusUnauthorized)
	return answer.Result(), nil
}

// TestDoctorJudgesTheFiles as the start of the controller does, and the machine and what GitHub answers unless
// it is told not to. A warning alone is a yes, and what is wrong with one of them hides nothing of the others.
func TestDoctorJudgesTheFiles(t *testing.T) {
	right, _ := withToken(t, asked, 0o600)
	open, token := withToken(t, strings.Replace(strings.Replace(asked, "https://github.com/acme/app", "https://ghes.example.com/acme/app, https://ghes.example.com/acme/lib", 1), "targets:", "  - {name: second, cpu: 1, memory: 1GiB, files: {/a: two}}\n"+
		"  - {name: third, cpu: 1, memory: 1GiB, files: {/a: three}}\nnetwork: {unsafePrivateNetworks: true}\ntargets:", 1), 0o644)
	for name, tc := range map[string]struct {
		text string
		code int
		says []string // each once, at the beginning of a line
		asks bool     // the machine and GitHub too
	}{
		"all is right":            {right, 0, []string{"good           the configuration: ", "warning        the isolation: ", "good           the profile runpool-standard: ", "good           the credential github: "}, false},
		"and the machine":         {right, 1, []string{"good           the configuration: ", `bad            the container engine: no\x1b[31m`, "bad            the address https://github.com/acme/app: ", "not looked at  the check of this machine: "}, true},
		"a refused configuration": {right + "logs: {}\nagain: 1\n", 1, []string{"bad            the configuration: ", "               " /* the second line */}, false},
		"three files": {strings.Replace(open, "profiles: [runpool-standard]", "profiles: [runpool-standard, second, third]", 1), 1,
			[]string{"warning        the networks: ", "warning        the server ghes.example.com: ", "good           the profile runpool-standard: ", "bad            the profile second: ", "bad            the profile third: ", "bad            the credential github: others may use the secret file " + token}, false},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			var github refusing
			c, words, asked := Command{Out: &out}, []string{"doctor", "--config", written(t, tc.text)}, false
			if !tc.asks {
				words = append(words, "--config-only")
			}
			code := c.run(t.Context(), words, c.doctor(doctor.Machine{Folder: t.TempDir(), From: func(_ context.Context, f *config.File, _ string, _ *slog.Logger) (controller.Parts, error) {
				asked = true
				return controller.Parts{
					File: f, Via: &github, Disks: func(context.Context) ([]disk.Space, error) { return nil, nil },
					Read: func(context.Context) (*state.Store, error) { return nil, state.ErrNoState },
				}, errors.New("no\x1b[31m") // which would have a terminal write in red
			}}))
			if asked != tc.asks || github.asked != tc.asks {
				t.Errorf("it asks the machine: %t, and GitHub: %t", asked, github.asked)
			}
			if code != tc.code {
				t.Errorf("it ends with %d; want %d", code, tc.code)
			}
			for _, line := range tc.says {
				if times := strings.Count("\n"+out.String(), "\n"+line); times != 1 {
					t.Errorf("it says %q %d times; want it once", line, times)
				}
			}
			if t.Failed() {
				t.Logf("it says\n%s", &out)
			}
		})
	}
}
