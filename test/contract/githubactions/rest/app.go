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
	self *Client           // asks as the App, and not as its installation
	may  map[string]string // what each token of Token may do, or nil for all that the App may
	last atomic.Pointer[appToken]
}

type appToken struct {
	Token secret.Text `json:"token"`
	Ends  time.Time   `json:"expires_at"`
}

// NewApp makes an App that sends its calls through h. self gives the token that
// the App signs with its key, so the key stays with whoever has it.
func NewApp(self TokenSource, h *http.Client) *App { return &App{http: h, self: New(self, h)} }

// Reader is the same App with tokens that find where it is installed and may do nothing there.
func (a *App) Reader() *App {
	return &App{http: a.http, self: a.self, may: map[string]string{"metadata": "read"}}
}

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
	made, err := a.token(ctx, here, asked{Permissions: a.may})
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
	narrow := asked{Permissions: to.Permissions}
	for _, one := range to.Repositories {
		// GitHub takes the name alone, and would give the one of this account that has it.
		owner, name, _ := strings.Cut(string(one), "/")
		if !strings.EqualFold(owner, here.Account.Login) {
			return secret.Text{}, errors.New("the App is installed in another account than the one of the repositories")
		}
		narrow.Repositories = append(narrow.Repositories, name)
	}
	made, err := a.token(ctx, here, narrow)
	return made.Token, err
}

// asked is what a token is asked for. GitHub gives all that the App has of what is left out.
type asked struct {
	Repositories []string          `json:"repositories,omitempty"`
	Permissions  map[string]string `json:"permissions,omitempty"`
}

// token makes one, and sends nothing when it asks for all.
func (a *App) token(ctx context.Context, here installed, to asked) (made appToken, err error) {
	var send any
	if len(to.Repositories)+len(to.Permissions) > 0 {
		send = to
	}
	const route = "/app/installations/{installation}/access_tokens"
	err = a.self.call(ctx, http.MethodPost, route,
		strings.NewReplacer("{installation}", strconv.FormatInt(here.ID, 10)), send, &made)
	if err == nil && made.Token.IsZero() {
		err = fmt.Errorf("%s %s: GitHub gave no token", http.MethodPost, route)
	}
	return made, err
}

// End ends the token that Token gave last, and the next call of Token makes another one. A
// program that asks for nothing more leaves none that somebody else could use.
func (a *App) End(ctx context.Context) error {
	last := a.last.Swap(nil)
	if last == nil {
		return nil
	}
	return New(func(context.Context) (secret.Text, error) { return last.Token, nil }, a.http).Revoke(ctx)
}

// Revoke ends the token of the client, which has to be one that an App made.
func (c *Client) Revoke(ctx context.Context) error {
	return c.call(ctx, http.MethodDelete, "/installation/token", strings.NewReplacer(), nil, nil)
}

// Known is how GitHub knows an account or a repository beside its name. It tells the name of
// one that is public to anybody who has either of the two.
type Known struct {
	ID   int64  `json:"id"`
	Node string `json:"node_id"`
}

// Installation is where an App is installed.
type Installation struct {
	ID           int64
	Account      string
	Known        Known                // of the account
	Repositories map[Repository]Known // that the App reaches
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
	found := Installation{ID: here.ID, Account: here.Account.Login, Known: here.Account.Known, Repositories: map[Repository]Known{}}
	for _, one := range reached.Repositories {
		found.Repositories[one.Name] = one.Known
	}
	return found, nil
}

type installed struct {
	ID      int64 `json:"id"`
	Account struct {
		Known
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
