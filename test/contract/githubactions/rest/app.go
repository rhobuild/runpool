// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest

import (
	"context"
	"errors"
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
	made, err := a.token(ctx, here, nil)
	if err != nil {
		return secret.Text{}, err
	}
	a.last.Store(&made)
	return made.Token, nil
}

// Grant is what a token may do, and in which repositories.
type Grant struct {
	Repositories []Repository
	Permissions  map[string]string // by the names of GitHub, such as contents, with read or write
}

// Narrow makes a token that may do what the grant says and no more. It lasts an hour, and
// each call makes another one.
func (a *App) Narrow(ctx context.Context, to Grant) (secret.Text, error) {
	if len(to.Repositories) == 0 || len(to.Permissions) == 0 {
		return secret.Text{}, errors.New("a grant with no repository or no permission is one of all that the App has")
	}
	here, err := a.installed(ctx)
	if err != nil {
		return secret.Text{}, err
	}
	asked := struct {
		Repositories []string          `json:"repositories"`
		Permissions  map[string]string `json:"permissions"`
	}{Permissions: to.Permissions}
	for _, one := range to.Repositories {
		// GitHub takes the name alone, and would give the one of this account that has it.
		owner, name, _ := strings.Cut(string(one), "/")
		if !strings.EqualFold(owner, here.Account.Login) {
			return secret.Text{}, errors.New("the App is installed in another account than the one of the repositories")
		}
		asked.Repositories = append(asked.Repositories, name)
	}
	made, err := a.token(ctx, here, asked)
	return made.Token, err
}

// token makes one, of all that the App may do when nothing is asked.
func (a *App) token(ctx context.Context, here installed, asked any) (made appToken, err error) {
	const route = "/app/installations/{installation}/access_tokens"
	err = a.self.call(ctx, http.MethodPost, route,
		strings.NewReplacer("{installation}", strconv.FormatInt(here.ID, 10)), asked, &made)
	if err == nil && made.Token.IsZero() {
		err = fmt.Errorf("%s %s: GitHub gave no token", http.MethodPost, route)
	}
	return made, err
}

// Revoke ends the token of the client, which has to be one that an App made.
func (c *Client) Revoke(ctx context.Context) error {
	return c.call(ctx, http.MethodDelete, "/installation/token", strings.NewReplacer(), nil, nil)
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
