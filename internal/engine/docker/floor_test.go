// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"net/http"
	"strings"
	"testing"
)

// TestTheFloorIsToldAndNotImposed: an older engine gives its facts like any other,
// and they say that it is not supported and from which version on one is.
func TestTheFloorIsToldAndNotImposed(t *testing.T) {
	for version, want := range map[string]bool{
		"28.5.1": false, "29.9.9": false, "29.10.0": false, "29.10.1-rc.1": false,
		Floor: true, "29.10.1+dfsg1": true, "29.10.1-0ubuntu1": true, "29.10.2-rc.1": true, "29.11.0": true, "30.0.0": true,
		"": false, "dev": false, "29.10": false, "99999999999999999999.0.0": false,
	} {
		t.Run(version, func(t *testing.T) {
			e := engineOf(t, func(r *http.Request) (int, any, error) {
				if strings.HasSuffix(r.URL.Path, "/version") {
					return http.StatusOK, map[string]any{"Version": version}, nil
				}
				return http.StatusOK, map[string]any{"CgroupVersion": "2"}, nil
			})
			facts, err := e.Facts(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if facts.Supported != want || facts.Floor != Floor || facts.Version != version {
				t.Errorf("version %q, supported %v from %q on; want %v", facts.Version, facts.Supported, facts.Floor, want)
			}
		})
	}
}
