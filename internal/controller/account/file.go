// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package account

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

const (
	// apart is the least between two readings of a file. Every scale set of a credential is
	// refused at the same time, and one reading serves them all.
	apart = 5 * time.Second
	// patience is how long a reading is waited for from its beginning on. A folder of another
	// machine may not answer for hours, and nothing ends who reads there.
	patience = 5 * time.Second
	// abandons is how old a reading is when another one begins beside it. One may never end
	// though the file answers whoever comes next. It keeps a thread of the system until then, so
	// they begin this far apart.
	abandons = time.Hour
	// settles is how long after another secret was seen the file is read once more. The first
	// half of a token looks like a token.
	settles = time.Second
)

// account is one credential.
type account struct {
	config.Credential
	hold *runners.Hold // of another one too, when counted gives the same for both
	read func(path string, othersMayRead bool) (secret.Text, error)
	log  *slog.Logger

	// mu guards what follows. Nobody has it while a file is read, or while something is logged.
	mu      sync.Mutex
	closed  bool
	held    secret.Text       // the last one that could be used
	clients map[string]client // that have it
	doubted bool              // it was refused, or its file could not be used, since the last reading began
	failed  error             // why the last reading gave nothing, or gives nothing yet
	told    map[string]bool   // each reason that was logged since a reading that was good and in time
	began   time.Time         // the last reading
	reading chan struct{}     // closed when nobody waits for that one any more, and nil from then on
}

func (a *account) secret(ctx context.Context) (secret.Text, error) {
	if err := a.look(ctx); err != nil {
		return secret.Text{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.lacks(); err != nil {
		return secret.Text{}, err
	}
	return a.held, nil
}

// look has the file read when that is due, and waits for it with patience. Its error is of the
// context alone.
func (a *account) look(ctx context.Context) error {
	a.mu.Lock()
	due, rests := a.held.IsZero() || a.doubted, apart
	if a.reading != nil { // it goes on, and is left when it is too old
		due, rests = true, abandons
	}
	if due && !a.closed && time.Since(a.began) >= rests {
		a.letGo()
		a.began, a.doubted, a.reading = time.Now(), false, make(chan struct{})
		go a.renew(a.held, a.reading)
	}
	reading, left := a.reading, patience-time.Since(a.began)
	a.mu.Unlock()
	if reading == nil {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-reading:
	case <-time.After(left):
		a.fail(reading, false, fmt.Errorf("the secret file %s was not read in %s", a.path(), patience))
	}
	return nil
}

// lacks says why there is no secret to use, or nothing when there is one. The lock is held.
func (a *account) lacks() error {
	switch {
	case a.closed:
		return errClosed
	case a.held.IsZero():
		return a.failed
	}
	return nil
}

// renew reads the file, and keeps what it has when that can be used.
func (a *account) renew(held secret.Text, reading chan struct{}) {
	text, err := a.next(held, reading)
	if err != nil {
		a.fail(reading, true, err)
		return
	}
	a.mu.Lock()
	wanted := a.reading == reading
	changed := wanted && !held.IsZero() && !text.Equal(held)
	if wanted {
		a.held, a.failed = text, nil
		if time.Since(a.began) < patience { // one that is slow each time is told of once too
			clear(a.told)
		}
		a.letGo()
	}
	if changed {
		a.leave()
	}
	a.mu.Unlock()
	if changed {
		a.log.Info("a credential has another secret, which is used from now on", "credential", a.Name)
	}
}

// fail keeps why a reading gave nothing, or gives nothing yet when it is not done. Of one that
// nobody wants any more it keeps nothing: the account was closed, or another one began since.
//
// The log has each reason once until a reading is good and in time, also when two of them take
// turns. With no secret to go on with, whoever asked for it is told.
func (a *account) fail(reading chan struct{}, done bool, why error) {
	a.mu.Lock()
	wanted := a.reading == reading
	if wanted {
		a.failed = why
	}
	if wanted && done {
		a.doubted = true // so it is read again with no other refusal
		a.letGo()
	}
	news := wanted && !a.held.IsZero() && !a.told[why.Error()]
	if news {
		a.told[why.Error()] = true
	}
	a.mu.Unlock()
	if news {
		a.log.Warn("the file of a credential cannot be used, and the secret that it had before is used on", "credential", a.Name, "error", why)
	}
}

// letGo ends the wait for a reading. The lock is held.
func (a *account) letGo() {
	if a.reading != nil {
		close(a.reading)
		a.reading = nil
	}
}

// next reads what comes after the secret that is held. Another one is read twice.
func (a *account) next(held secret.Text, reading chan struct{}) (secret.Text, error) {
	text, err := a.usable()
	if err != nil || held.IsZero() || text.Equal(held) {
		return text, err
	}
	select {
	case <-time.After(settles):
	case <-reading:
		return secret.Text{}, errClosed
	}
	again, err := a.usable()
	if err == nil && !again.Equal(text) {
		err = fmt.Errorf("the secret file %s is being written", a.path())
	}
	return again, err
}

// usable reads the file once, and refuses what nobody could be asked with.
func (a *account) usable() (secret.Text, error) {
	text, err := a.read(a.path(), a.UnsafeFilePermissions)
	if err != nil || a.ofRegistry() {
		return text, err
	}
	if err := githubactions.Check(a.opens(text)); err != nil {
		return secret.Text{}, fmt.Errorf("the secret file %s: %w", a.path(), err)
	}
	return text, nil
}

func (a *account) ofRegistry() bool { return a.Registry != (config.Registry{}) }

// path is the one file that a credential has, whatever its form is.
func (a *account) path() string {
	return cmp.Or(a.GitHubTokenFile, a.GitHubApp.PrivateKeyFile, a.Registry.PasswordFile)
}

// opens is what a secret of the file opens at GitHub.
func (a *account) opens(text secret.Text) credential.Secret {
	if app := a.GitHubApp; app != (config.GitHubApp{}) {
		return credential.Secret{App: &credential.AppKey{ClientID: app.ClientID, InstallationID: app.InstallationID, PrivateKey: text}}
	}
	return credential.Secret{Token: text}
}
