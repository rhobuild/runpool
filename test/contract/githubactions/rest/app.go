// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

// early is how long before its end a token is given no more. It covers the call
// that takes it and a clock that is behind GitHub's.
const early = 5 * time.Minute

// App is a GitHub App that is installed in one place. With it a program can go
// on for longer than the hour that a token lasts.
type App struct {
	http *http.Client
	self *Client // asks as the App, and not as its installation
	last atomic.Pointer[appToken]
}

type appToken struct {
	Token secret.Text `json:"token"`
	Ends  time.Time   `json:"expires_at"`
}

// NewApp makes an App that sends its calls through h. self gives the token that
// the App signs with its key, so the key stays with whoever has it.
func NewApp(self TokenSource, h *http.Client) *App { return &App{http: h, self: New(self, h)} }

// Token is a TokenSource. It gives the token of the installation, and makes
// another one in time. Of two calls that come when there is none, each may make
// its own, and both are good.
func (a *App) Token(ctx context.Context) (secret.Text, error) {
	if last := a.last.Load(); last != nil && time.Until(last.Ends) > early {
		return last.Token, nil
	}
	here, err := a.installed(ctx)
	if err != nil {
		return secret.Text{}, err
	}
	const route = "/app/installations/{installation}/access_tokens"
	var made appToken
	err = a.self.call(ctx, http.MethodPost, route,
		strings.NewReplacer("{installation}", strconv.FormatInt(here.ID, 10)), nil, &made)
	if err == nil && made.Token.IsZero() {
		err = fmt.Errorf("%s %s: GitHub gave no token", http.MethodPost, route)
	}
	if err != nil {
		return secret.Text{}, err
	}
	a.last.Store(&made)
	return made.Token, nil
}

// Installation is where an App is installed.
type Installation struct {
	ID           int64
	Account      string
	Repositories map[Repository]int64 // that the App reaches, each with its number
}

// Installation finds the one place where the App is installed.
func (a *App) Installation(ctx context.Context) (Installation, error) {
	here, err := a.installed(ctx)
	if err != nil {
		return Installation{}, err
	}
	reached, err := New(a.Token, a.http).list(ctx, "/installation/repositories?", strings.NewReplacer())
	if err != nil {
		return Installation{}, err
	}
	found := Installation{ID: here.ID, Account: here.Account.Login, Repositories: map[Repository]int64{}}
	for _, one := range reached.Repositories {
		found.Repositories[one.Name] = one.ID
	}
	return found, nil
}

type installed struct {
	ID      int64 `json:"id"`
	Account struct {
		Login string `json:"login"`
	} `json:"account"`
}

// installed refuses to choose among several places, since the App would act in
// one that nobody meant.
func (a *App) installed(ctx context.Context) (installed, error) {
	const route = "/app/installations"
	var places []installed
	if err := a.self.call(ctx, http.MethodGet, route, strings.NewReplacer(), nil, &places); err != nil {
		return installed{}, err
	}
	if len(places) != 1 {
		return installed{}, fmt.Errorf("%s %s: the App is installed in %d places, and has to be in one", http.MethodGet, route, len(places))
	}
	return places[0], nil
}
