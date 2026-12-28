// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package account keeps one account for each credential of the configuration: the secret that
// its file had, who asks GitHub by it, and until when GitHub asked to wait. It alone opens the
// file of a secret.
//
// A file is read when its secret is needed first, and again after whoever used the secret was
// refused. What cannot be read then ends no secret that is here, since many programs replace a
// file in more than one step.
package account

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

var errClosed = errors.New("it is used no more, since the program ends")

// Accounts are those of one configuration. Every method may be called at any time, and none
// waits for GitHub.
type Accounts struct {
	named     map[string]*account // it never changes, so no lock is of all of them
	subsystem string
	via       http.RoundTripper
}

// New opens no file. The subsystem is the part of Runpool that asks, as GitHub is told, and via
// carries the requests as githubactions.ClientConfig says.
//
// It warns of each file that may be open to others, whatever its mode is now: what makes the
// file again may give it another one.
func New(from []config.Credential, subsystem string, via http.RoundTripper, log *slog.Logger) *Accounts {
	a := &Accounts{named: map[string]*account{}, subsystem: subsystem, via: via}
	holds := map[config.Credential]*runners.Hold{}
	for _, c := range from {
		one := &account{Credential: c, hold: holds[counted(c)], read: credential.Read, log: log,
			clients: map[string]client{}, told: map[string]bool{}}
		if one.hold == nil {
			one.hold = new(runners.Hold)
			holds[counted(c)] = one.hold
		}
		a.named[c.Name] = one
		if c.UnsafeFilePermissions {
			log.Warn("the file of a credential is used whoever else may read or change it, since unsafeFilePermissions says so", "credential", c.Name, "file", one.path())
		}
	}
	return a
}

// counted is by what GitHub counts requests, as far as the configuration tells: the token of a
// file, or an installation of an App, whichever of its keys signs. Two credentials with the same
// one are equal here. GitHub counts the user of a token, and two files may have tokens of one
// user: nothing here says so, and each file has a pause of its own.
func counted(c config.Credential) config.Credential {
	c.Name, c.UnsafeFilePermissions, c.GitHubApp.PrivateKeyFile = "", false, ""
	return c
}

// Client gives who asks GitHub about an address by a credential. It is the same one for as long
// as it serves, so whoever asks for it before each use has the last secret that was read. It
// waits some seconds at most, and that only while the file of the secret is read.
func (a *Accounts) Client(ctx context.Context, name, url string) (*githubactions.Client, error) {
	one, err := a.account(name)
	if err != nil {
		return nil, err
	}
	if one.ofRegistry() {
		return nil, fmt.Errorf("the credential %s is of a registry, and does not go to GitHub", name)
	}
	got, err := one.client(ctx, url, githubactions.ClientConfig{Subsystem: a.subsystem, Transport: a.via})
	if err != nil {
		return nil, fmt.Errorf("the credential %s: %w", name, err)
	}
	return got, nil
}

// Login gives what opens a registry by a credential, and waits as Client does.
func (a *Accounts) Login(ctx context.Context, name, registry string) (*engine.Login, error) {
	one, err := a.account(name)
	if err != nil {
		return nil, err
	}
	if !one.ofRegistry() {
		return nil, fmt.Errorf("the credential %s is of GitHub, and does not go to a registry", name)
	}
	password, err := one.secret(ctx)
	if err != nil {
		return nil, fmt.Errorf("the credential %s: %w", name, err)
	}
	return &engine.Login{Registry: registry, User: secret.Hide(one.Registry.Username), Password: password}, nil
}

// Heard takes the error of what a client of a credential asked, or of a pull by its login, which
// has no client. It is given every error, however many come, and each one once, as soon as it is
// there. After a refusal the file is read again by a next Client or Login, at most once in some
// seconds. When GitHub asks to wait, the pause of the credential begins, whoever asked.
//
// What it gives is the error to tell. It is the same one, with a runners.Limited in it when GitHub
// asks to wait. It says too why the file gave no other secret when that is so, since whoever is
// refused goes on with the client of before.
func (a *Accounts) Heard(name string, by *githubactions.Client, err error) error {
	one := a.named[name]
	if one == nil {
		return err
	}
	told := limited(one.heard(by, err))
	one.hold.Heard(told)
	return told
}

// Hold gives the pause of a credential, which outlasts its secret. It is one for all with the
// same file of a token, or the same installation of an App. A name that the configuration does
// not have gets a new one each time: nothing says of two scale sets with no known credential that
// one limit is of both.
func (a *Accounts) Hold(name string) *runners.Hold {
	if one := a.named[name]; one != nil {
		return one.hold
	}
	return new(runners.Hold)
}

// Close lets go whoever waits for a file, and ends the connections that wait for a next request.
// A call that goes on keeps its own. Whoever still asks by a client that another one replaced may
// leave one open, which ends by itself after some time with no request.
func (a *Accounts) Close() {
	for _, one := range a.named {
		one.close()
	}
}

func (a *Accounts) account(name string) (*account, error) {
	if one := a.named[name]; one != nil {
		return one, nil
	}
	return nil, fmt.Errorf("the configuration has no credential %q", name)
}
