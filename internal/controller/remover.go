// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"log/slog"
	"net/http"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller/account"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
)

// Remover gives what finds the scale sets of a machine whose controller is over, by the credentials of
// its configuration. Via is that of Parts. What it opened is closed by what comes with it.
func Remover(f *config.File, via http.RoundTripper) (scalesets.Remover, func()) {
	// What fails is in the errors that it gives, and there is no controller to log for.
	accounts := account.New(f.Credentials, "uninstall", via, slog.New(slog.DiscardHandler))
	return scalesets.NewRemover(entries(f), Targets{accounts}.At, accounts.Hold), accounts.Close
}
