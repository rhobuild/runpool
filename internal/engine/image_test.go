// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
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

func TestALoginIsNotPrinted(t *testing.T) {
	const registry, user, password = "ghcr.io", "a-user", "a-password"
	login := NewLogin(registry, user, password)
	if gotUser, gotPassword := login.Reveal(); gotUser != user || gotPassword != password {
		t.Fatal("the adapter gets another login")
	}
	if gotUser, gotPassword := (Login{Registry: registry}).Reveal(); gotUser != "" || gotPassword != "" {
		t.Errorf("a login that says nothing has %q and %q", gotUser, gotPassword)
	}
	type kept struct{ Login *Login }
	type copied struct{ login Login }
	var log bytes.Buffer
	both := slog.New(slog.NewMultiHandler(slog.NewTextHandler(&log, nil), slog.NewJSONHandler(&log, nil)))
	both.Info("it asks", "login", login, "again", *login, "inside", kept{login}, "all", []Login{*login}, "none", (*Login)(nil))
	document, err := json.Marshal(login)
	if err != nil {
		t.Fatal(err)
	}
	printed := map[string]string{"a log": log.String(), "a document": string(document), "inside another value": fmt.Sprintf("%+v %#v", kept{login}, copied{*login})}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		printed[verb] = fmt.Sprintf(verb+" "+verb, login, *login)
	}
	for where, text := range printed {
		if !strings.Contains(text, registry) && where != "inside another value" {
			t.Errorf("%s does not show the registry: %s", where, text)
		}
		for _, hidden := range []string{user, password, fmt.Sprintf("%x", password), "panicked"} {
			if strings.Contains(text, hidden) {
				t.Errorf("%s shows %q: %s", where, hidden, text)
			}
		}
	}
}
