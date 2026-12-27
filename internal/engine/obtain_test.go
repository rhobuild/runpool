// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestAnImageIsObtainedByItsDigestAlone: a tag of the machine may have other bytes, and
// an ID would serve until somebody removes the image.
func TestAnImageIsObtainedByItsDigestAlone(t *testing.T) {
	e := enginetest.New(t, enginetest.Machine())
	id := e.Add(engine.Image{Architecture: "amd64", Names: []string{"runner:1"}}, nil)
	for _, name := range []string{"runner:1", id, ""} {
		if got, err := engine.Obtain(t.Context(), e, name, "amd64", nil); err == nil {
			t.Errorf("%q gave %+v", name, got)
		}
	}
}

// TestAnImageIsPulledOnlyWhenItIsNotThere: an engine that does not answer says nothing of
// what the machine has.
func TestAnImageIsPulledOnlyWhenItIsNotThere(t *testing.T) {
	e := enginetest.New(t, enginetest.Machine())
	name := e.Publish("registry.test/runner:1", engine.Image{Architecture: "amd64"}, nil, nil)
	mend := e.Break(enginetest.Image, enginetest.Always(engine.ErrUnavailable))
	if _, err := engine.Obtain(t.Context(), e, name, "amd64", nil); !errors.Is(err, engine.ErrUnavailable) || e.Calls(enginetest.Pull) != 0 {
		t.Errorf("with no answer it gave %v, and pulled %d times", err, e.Calls(enginetest.Pull))
	}
	mend()
	for range 2 {
		if got, err := engine.Obtain(t.Context(), e, name, "amd64", nil); err != nil || !strings.HasSuffix(name, "@"+got.Digest) {
			t.Errorf("it gave %+v, %v", got, err)
		}
	}
	if pulls := e.Calls(enginetest.Pull); pulls != 1 {
		t.Errorf("it pulled %d times", pulls)
	}
}

// TestAnImageOfAnotherArchitectureIsNotGiven, also when the machine has it.
func TestAnImageOfAnotherArchitectureIsNotGiven(t *testing.T) {
	e := enginetest.New(t, enginetest.Machine())
	name := e.Publish("registry.test/runner:1", engine.Image{Architecture: "arm64"}, nil, nil)
	if _, err := e.Pull(t.Context(), name, "arm64", nil); err != nil {
		t.Fatal(err)
	}
	if got, err := engine.Obtain(t.Context(), e, name, "amd64", nil); err == nil || !strings.Contains(err.Error(), "arm64") {
		t.Errorf("it gave %+v, %v", got, err)
	}
}

// TestAPullThatFailsNamesTheRegistryOfItsLogin, whatever the engine says of it.
func TestAPullThatFailsNamesTheRegistryOfItsLogin(t *testing.T) {
	e := enginetest.New(t, enginetest.Machine())
	login := &engine.Login{Registry: "registry.test", User: secret.Hide("a-user"), Password: secret.Hide("a-password")}
	name := e.Publish("registry.test/runner:1", engine.Image{Architecture: "amd64"}, nil, login)
	denied := errors.New("access is denied")
	e.Break(enginetest.Pull, enginetest.Always(denied))
	_, err := engine.Obtain(t.Context(), e, name, "amd64", login)
	if !errors.Is(err, denied) {
		t.Fatalf("it gave %v", err)
	}
	if said := err.Error(); !strings.Contains(said, login.Registry) || strings.Contains(said, "a-user") || strings.Contains(said, "a-password") {
		t.Errorf("it says %q", said)
	}
}
