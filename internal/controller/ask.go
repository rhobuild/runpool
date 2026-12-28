// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"

	"github.com/rhobuild/runpool/v2/internal/controller/account"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
)

// asker is who asks GitHub about one address by one credential.
type asker struct {
	accounts        *account.Accounts
	credential, url string
}

// ask has GitHub asked by the last secret of the credential, and gives the error to tell. It
// looks up the client each time, since a refusal may bring another secret. No lock is held
// while GitHub is asked.
func (a asker) ask(ctx context.Context, do func(*githubactions.Client) error) error {
	client, err := a.accounts.Client(ctx, a.credential, a.url)
	if err != nil {
		return err
	}
	return a.accounts.Heard(a.credential, client, do(client))
}
