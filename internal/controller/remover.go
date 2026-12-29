// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"log/slog"
	"net/http"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller/account"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
)

// Remover takes the scale sets of a machine whose controller is over, and their runners, out of GitHub.
type Remover struct {
	scalesets.Remover
	accounts *account.Accounts
}

// NewRemover gives one that asks by the credentials of a configuration. Via is that of Parts.
func NewRemover(f *config.File, via http.RoundTripper) Remover {
	// What fails is in the errors that it gives, and there is no controller to log for.
	accounts := account.New(f.Credentials, "uninstall", via, slog.New(slog.DiscardHandler))
	return Remover{scalesets.NewRemover(entries(f), Targets{accounts}.At, accounts.Hold), accounts}
}

// Runners gives who asks about the runners of a set that Find found, with the pause of its credential.
func (r Remover) Runners(of scalesets.Row) (runners.GitHub, *runners.Hold) {
	return GitHub{r.accounts, of}, r.accounts.Hold(of.Credential)
}

// Close ends what it opened to ask GitHub.
func (r Remover) Close() { r.accounts.Close() }
