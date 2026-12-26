// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

func TestAnImageIsNamedByItsBytes(t *testing.T) {
	for name, want := range map[string]bool{
		someImage:                              true,
		"ghcr.io/acme/runner@" + someImage:     true,
		"localhost:5000/runner:1@" + someImage: true,
		"":                                     false,
		"runner":                               false,
		"ghcr.io/acme/runner:latest":           false,
		"0123456789ab":                         false,
		someImage[:len(someImage)-1]:           false,
		someImage + "0":                        false,
		strings.ToUpper(someImage):             false,
		"@" + someImage:                        false,
		"a runner@" + someImage:                false,
		someImage + "\n":                       false,
	} {
		if Pinned(name) != want {
			t.Errorf("Pinned(%q) is %t", name, !want)
		}
	}
	refused(t, capsule(), func(c *Container) { c.Image = "ghcr.io/acme/runner:latest" }, "named by neither a digest nor an ID")
}

func TestALoginShowsItsRegistryAlone(t *testing.T) {
	login := Login{Registry: "ghcr.io", User: secret.Hide("a-user"), Password: secret.Hide("a-password")}
	document, err := json.Marshal(login)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{fmt.Sprintf("%+v", login), fmt.Sprintf("%#v", &login), string(document)} {
		if !strings.Contains(text, "ghcr.io") || strings.Contains(text, "a-user") || strings.Contains(text, "a-password") {
			t.Errorf("it shows %s", text)
		}
	}
}
