// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"errors"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// PrivateUser and PrivatePassword open the registry of Host.Private, and no other text
// of a host has them.
const (
	PrivateUser     = "user-of-the-suite"
	PrivatePassword = "password-of-the-suite"
)

// obtainsAPrivateImage follows a tag as whoever runs a job does. Its image comes with the
// login of its registry, and again after somebody removed it.
func obtainsAPrivateImage(t *testing.T, h Host) {
	ctx, e := t.Context(), h.Engine
	registry, _, _ := strings.Cut(h.Private, "/")
	login := &engine.Login{Registry: registry, User: secret.Hide(PrivateUser), Password: secret.Hide(PrivatePassword)}
	digest, err := e.Digest(ctx, h.Private, login)
	if err != nil {
		t.Fatal(err)
	}
	name := h.Private + "@" + digest
	type answer struct { // with no embedded error, or a print of one would ask that for its text
		image engine.Image
		err   error
	}
	obtain := func(login *engine.Login) answer {
		image, err := engine.Obtain(ctx, e, name, h.Architecture, login)
		return answer{image, err}
	}
	pulled := h.Private[:strings.LastIndex(h.Private, ":")] + "@" + digest // by which the machine has it
	for _, byName := range []bool{false, true} {
		both := make(chan answer)
		for range 2 {
			go func() { both <- obtain(login) }()
		}
		one, two := <-both, <-both
		if one.err != nil || two.err != nil || one.image.ID == "" || one.image.ID != two.image.ID || one.image.Digest != digest {
			t.Fatalf("two who asked at once were given %+v and %+v", one, two)
		}
		// The registry gives nothing with no login, so this one is of the machine.
		if got := obtain(nil); got.err != nil || got.image.ID != one.image.ID {
			t.Errorf("what the machine has was given as %+v", got)
		}
		removed := one.image.ID
		if byName {
			removed = pulled
		}
		if err := e.RemoveImage(ctx, removed); err != nil {
			t.Fatal(err)
		}
	}
	for with, login := range map[string]*engine.Login{
		"no login":         nil,
		"another password": {Registry: registry, User: login.User, Password: secret.Hide(PrivatePassword + "-of-before")},
	} {
		_, asked := e.Digest(ctx, h.Private, login)
		for call, err := range map[Call]error{Digest: asked, Pull: obtain(login).err} {
			if err == nil {
				t.Errorf("%s: the registry answered to %s", call, with)
			} else if said := err.Error(); !strings.Contains(said, registry) || strings.Contains(said, PrivateUser) || strings.Contains(said, PrivatePassword) {
				t.Errorf("%s: of %s it says %q", call, with, said)
			}
		}
	}
	if got, err := e.Image(ctx, name); !errors.Is(err, engine.ErrNotFound) {
		t.Errorf("after the refusals the machine has %+v, %v", got, err)
	}
}
