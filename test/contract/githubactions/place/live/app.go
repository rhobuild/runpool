// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

// The names by which the environment gives the App of the test organization.
const (
	theApp = "RUNPOOL_CONTRACT_APP_CLIENT_ID"
	itsKey = "RUNPOOL_CONTRACT_APP_PRIVATE_KEY"
)

// ErrNoApp is an environment that gives no App.
var ErrNoApp = errors.New("set " + theApp + " and " + itsKey + ": this asks the real GitHub")

// App is the one that is installed in the test organization.
type App struct {
	ID  string
	Key secret.Text
}

// Given takes the App from the environment, and its key out of it: the programs that
// the caller starts have no use for it.
func Given() (App, error) {
	app := App{ID: os.Getenv(theApp), Key: secret.Hide(os.Getenv(itsKey))}
	if app.ID == "" || app.Key.IsZero() {
		return App{}, ErrNoApp
	}
	return app, os.Unsetenv(itsKey)
}

// Open is the place where the App is installed.
func (a App) Open(ctx context.Context) (*Place, error) {
	signer, err := signs(a.Key)
	if err != nil {
		return nil, err
	}
	return New(ctx, Config{App: &scaleset.SignerJWTProvider{ClientID: a.ID, Signer: signer}})
}

// signs reads the key of an App, in the form in which GitHub gives it.
func signs(key secret.Text) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(key.Reveal()))
	if block == nil {
		return nil, errors.New("the key of the App is not in PEM")
	}
	read, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("the key of the App cannot be read") // and its error stays here
	}
	return read, nil
}
