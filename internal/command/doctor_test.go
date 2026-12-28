// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

// TestDoctorJudgesTheFiles as the start of the controller does. A warning alone is a yes, and what is
// wrong with one of them hides nothing of the others.
func TestDoctorJudgesTheFiles(t *testing.T) {
	right, _ := withToken(t, asked, 0o600)
	open, token := withToken(t, strings.Replace(asked, "targets:", "  - {name: second, cpu: 1, memory: 1GiB, files: {/a: two}}\n"+
		"  - {name: third, cpu: 1, memory: 1GiB, files: {/a: three}}\nnetwork: {unsafePrivateNetworks: true}\ntargets:", 1), 0o644)
	for name, tc := range map[string]struct {
		text string
		code int
		says []string // each at the beginning of a line
	}{
		"all is right":            {right, 0, []string{"good           the configuration: ", "warning        the isolation: ", "good           the profile runpool-standard: ", "good           the credential github: "}},
		"a refused configuration": {right + "logs: {}\nagain: 1\n", 1, []string{"bad            the configuration: ", "               " /* the second line */}},
		"three files": {strings.Replace(open, "profiles: [runpool-standard]", "profiles: [runpool-standard, second, third]", 1), 1,
			[]string{"warning        the networks: ", "good           the profile runpool-standard: ", "bad            the profile second: ", "bad            the profile third: ", "bad            the credential github: others may use the secret file " + token}},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			code := Command{Out: &out}.doctor(t.Context(), []string{"--config-only", "--config", written(t, tc.text)}, t.TempDir())
			if code != tc.code {
				t.Errorf("it ends with %d; want %d", code, tc.code)
			}
			for _, line := range tc.says {
				if !strings.Contains("\n"+out.String(), "\n"+line) {
					t.Errorf("it does not say %q", line)
				}
			}
			if t.Failed() {
				t.Logf("it says\n%s", &out)
			}
		})
	}
}
