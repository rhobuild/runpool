// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestAnErrorShowsNothingOfItsLogin, whether Docker refuses the call or tells the error in
// the news of a pull. It goes on saying the image, the rest of the text and its kind.
func TestAnErrorShowsNothingOfItsLogin(t *testing.T) {
	of := func(user, password string) *engine.Login {
		return &engine.Login{Registry: "registry.example", User: secret.Hide(user), Password: secret.Hide(password)}
	}
	marked := of("some body@example.com", "p&ss/w:rd+1%")
	for name, c := range map[string]struct {
		login      *engine.Login
		text, want string
	}{
		"as it was given": {marked, "some body@example.com with p&ss/w:rd+1% is refused", "[hidden] with [hidden] is refused"},
		"in a query": {marked, `Get "https://auth.example/token?account=some+body%40example.com&password=p%26ss%2Fw%3Ard%2B1%25": refused`,
			`Get "https://auth.example/token?account=[hidden]&password=[hidden]": refused`},
		"in a path": {marked, "https://auth.example/some%20body@example.com/p&ss%2Fw:rd+1%25/token", "https://auth.example/[hidden]/[hidden]/token"},
		"before a host": {marked, "https://some%20body%40example.com:p&ss%2Fw%3Ard+1%25@auth.example/token",
			"https://[hidden]:[hidden]@auth.example/token"},
		"whose password begins with the user": {of("some", "somebody"), "some with somebody", "[hidden] with [hidden]"},
		"with no user":                        {of("", "a word"), "one with a word", "one with [hidden]"},
		"with no password":                    {of("somebody", ""), "somebody with none", "[hidden] with none"},
		"with neither":                        {of("", ""), "one with none", "one with none"},
		"with a short user":                   {of("e", "a word"), "account=e timed out", "account=[hidden] tim[hidden]d out"},
	} {
		refuses := func(*http.Request) (int, any, error) { return said(http.StatusNotFound, c.text) }
		limits := func(*http.Request) (int, any, error) { return said(http.StatusTooManyRequests, c.text) }
		tells := func(*http.Request) (int, any, error) {
			return http.StatusOK, map[string]any{"errorDetail": map[string]any{"message": c.text}}, nil
		}
		digest := func(ctx context.Context, e *Engine) error {
			_, err := e.Digest(ctx, "registry.example/image:1", c.login)
			return err
		}
		pull := func(ctx context.Context, e *Engine) error {
			_, err := e.Pull(ctx, pinned, "arm64", c.login)
			return err
		}
		for call, one := range map[string]struct {
			by    daemon
			ask   func(ctx context.Context, e *Engine) error
			named string
			kind  error
		}{
			"Digest":              {refuses, digest, "ask the registry for registry.example/image:1: ", engine.ErrNotFound},
			"Pull":                {refuses, pull, "pull " + pinned + ": ", engine.ErrNotFound},
			"Pull in its news":    {tells, pull, "pull " + pinned + ": ", nil},
			"Digest over a limit": {limits, digest, "ask the registry for registry.example/image:1: ", engine.ErrLimited},
			"Pull over a limit":   {limits, pull, "pull " + pinned + ": ", engine.ErrLimited},
		} {
			t.Run(name+" by "+call, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) { // it is tried again after a pause
					err := one.ask(t.Context(), engineOf(t, one.by))
					if err == nil || !strings.HasPrefix(err.Error(), one.named) || !strings.HasSuffix(err.Error(), c.want) {
						t.Errorf("it says %v\nwant %s … %s", err, one.named, c.want)
					}
					if one.kind != nil && !errors.Is(err, one.kind) {
						t.Errorf("%v is not %v", err, one.kind)
					}
				})
			})
		}
	}
}
