// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package account

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
)

// renews is how old a client has to be for its refusal to end it though its secret is the same.
// A client keeps the token that GitHub gave it for the hour that the token says, also once
// GitHub refuses that token, and only a new client gets another. The token of a young one is
// new, so the refusal is of the credential, and a client for each refusal would help nobody.
const renews = 10 * time.Minute

// client is who asks about one address, and since when.
type client struct {
	*githubactions.Client
	made time.Time
}

// client gives the one of an address, and makes it when there is none.
func (a *account) client(ctx context.Context, url string, with githubactions.ClientConfig) (*githubactions.Client, error) {
	at, err := address.Parse(url)
	if err != nil {
		return nil, fmt.Errorf("the address of the target: %w", err)
	}
	if err := a.look(ctx); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.lacks(); err != nil {
		return nil, err
	}
	if has, is := a.clients[key(at)]; is {
		return has.Client, nil
	}
	with.ConfigURL, with.Credential = at.URL, a.opens(a.held)
	made, err := githubactions.NewClient(with) // it asks nothing, so nobody waits for the lock
	if err != nil {
		return nil, err
	}
	a.clients[key(at)] = client{made, time.Now()}
	return made, nil
}

// key is the same for each spelling of an address.
func key(at address.Address) string { return strings.ToLower(at.URL) }

// heard has the file read again after a refusal, and after what is not there, as GitHub says of
// what a credential may not see. An engine tells the refusal of a registry as any other failure,
// so there each one counts.
func (a *account) heard(by *githubactions.Client, err error) error {
	refused := errors.Is(err, githubactions.ErrRefused)
	if err == nil || !refused && !errors.Is(err, githubactions.ErrNotFound) && !a.ofRegistry() {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.doubted = true
	for at, one := range a.clients {
		if refused && one.Client == by && time.Since(one.made) >= renews {
			one.Close()
			delete(a.clients, at)
		}
	}
	if a.failed == nil {
		return err
	}
	// It does not begin as the refusal alone does: whoever keeps the beginning of a long text
	// would take this one for the same.
	return fmt.Errorf("by the last secret of the credential %s: %w; its file gives no other: %w", a.Name, err, a.failed)
}

// leave ends every client. The lock is held.
func (a *account) leave() {
	for _, one := range a.clients {
		one.Close()
	}
	clear(a.clients)
}

func (a *account) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	a.letGo()
	a.leave()
}
