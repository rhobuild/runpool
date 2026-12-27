// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestARunnerMayNotUpdateItself: GitHub is asked for it when a scale set is made
// and when one is found that permits it. A runner that updates itself is no
// longer the one of the image that was tested.
func TestARunnerMayNotUpdateItself(t *testing.T) {
	const permits = `{"id":7,"name":"set","runnerGroupId":1,"runnerSetting":{"disableUpdate":false}}`
	for name, found := range map[string]string{
		"a scale set that is made":  `{"count":0,"value":[]}`,
		"a scale set that is found": `{"count":1,"value":[` + permits + `]}`,
	} {
		t.Run(name, func(t *testing.T) {
			written := 0
			answer := func(w io.Writer, body string) {
				if _, err := io.WriteString(w, body); err != nil {
					t.Error(err)
				}
			}
			server := httptest.NewTestServer(t, authenticating(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.Contains(r.URL.Path, "runnergroups"):
					answer(w, `{"count":1,"value":[{"id":1,"name":"Default","isDefaultGroup":true}]}`)
				case r.Method == http.MethodGet:
					answer(w, found)
				default: // It keeps what it is given, as GitHub does.
					written++
					set := map[string]any{}
					if err := json.NewDecoder(r.Body).Decode(&set); err != nil {
						t.Error(err)
					}
					set["id"] = 7
					if err := json.NewEncoder(w).Encode(set); err != nil {
						t.Error(err)
					}
				}
			}))
			client, err := NewClient(ClientConfig{ConfigURL: "https://example.com/acme/app",
				Credential: credential.Secret{Token: secret.Hide("t0ken")}, Transport: server.Client().Transport})
			if err != nil {
				t.Fatal(err)
			}
			set, err := client.EnsureScaleSet(t.Context(), "", "set", 0, true, func() error { return nil })
			if err != nil || !set.DisableUpdate || written != 1 {
				t.Errorf("GitHub was written to %d times and has %+v: %v", written, set, err)
			}
		})
	}
}
