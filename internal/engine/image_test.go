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
	if login.Password() != password {
		t.Fatal("the adapter gets another password")
	}
	if got := (Login{Registry: registry}).Password(); got != "" {
		t.Errorf("a login with no password has %q", got)
	}
	type kept struct{ login *Login }
	type copied struct{ login Login }
	var log bytes.Buffer
	both := slog.New(slog.NewMultiHandler(slog.NewTextHandler(&log, nil), slog.NewJSONHandler(&log, nil)))
	both.Info("it asks", "login", login, "again", *login)
	document, err := json.Marshal(login)
	if err != nil {
		t.Fatal(err)
	}
	printed := map[string]string{"a log": log.String(), "a document": string(document), "inside another value": fmt.Sprintf("%+v %#v", kept{login}, copied{*login})}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		printed[verb] = fmt.Sprintf(verb+" "+verb, login, *login)
		if strings.Contains(printed[verb], user) {
			t.Errorf("%s shows the user: %s", verb, printed[verb])
		}
	}
	if strings.Contains(log.String(), user) || !strings.Contains(log.String(), registry) {
		t.Errorf("a log shows more, or less, than the registry: %s", log.String())
	}
	for where, text := range printed {
		if strings.Contains(text, password) || strings.Contains(text, fmt.Sprintf("%x", password)) {
			t.Errorf("%s shows the password: %s", where, text)
		}
	}
}
