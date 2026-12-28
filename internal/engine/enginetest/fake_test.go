// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"testing"
	"testing/synctest"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestTheFakeKeepsThePort by the cases that hold the adapter of a real Docker in
// test/contract/engine, so no other test rests on an engine that does otherwise.
func TestTheFakeKeepsThePort(t *testing.T) {
	const tag, private, arch = "registry.test/guest:1", "private.test/guest:1", "amd64"
	guest := map[string]Program{GuestPath: Guest}
	Suite(t, func(t *testing.T, judge func(*testing.T, Host)) {
		synctest.Test(t, func(t *testing.T) {
			e := New(t, Machine())
			h := Host{
				Engine: e, Instance: "suite", Tag: tag, Private: private, Architecture: arch,
				Image:    e.Publish(tag, engine.Image{Architecture: arch, Names: []string{tag}}, guest, nil),
				Untagged: e.Add(engine.Image{Architecture: arch}, guest),
				Place:    e.Place,
				Lost:     func(*testing.T) (engine.Engine, func() func()) { return e, func() func() { return e.Down(true) } },
			}
			e.Publish(private, engine.Image{Architecture: arch}, guest, &engine.Login{
				Registry: "private.test", User: secret.Hide(PrivateUser), Password: secret.Hide(PrivatePassword),
			})
			if _, err := e.Pull(t.Context(), h.Image, arch, nil); err != nil {
				t.Fatal(err)
			}
			judge(t, h)
		})
	})
}
