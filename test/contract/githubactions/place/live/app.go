// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// The names by which the environment gives the App of the test organization.
const (
	AppName = "RUNPOOL_CONTRACT_APP_CLIENT_ID"
	KeyName = "RUNPOOL_CONTRACT_APP_PRIVATE_KEY"
)

// ErrNoApp is an environment that gives no App.
var ErrNoApp = errors.New("set " + AppName + " and " + KeyName + ": this asks the real GitHub")

// App is the one that is installed in the test organization.
type App struct {
	ID  string
	Key secret.Text
}

// Given takes the App from the environment, and its key out of it: the programs that
// the caller starts have no use for it.
func Given() (App, error) {
	app := App{ID: os.Getenv(AppName), Key: secret.Hide(os.Getenv(KeyName))}
	if app.ID == "" || app.Key.IsZero() {
		return App{}, ErrNoApp
	}
	return app, os.Unsetenv(KeyName)
}

// Open is the place where the App is installed, asked once in each time that is given.
func (a App) Open(ctx context.Context, every time.Duration) (*Place, error) {
	signer, err := a.signer()
	if err != nil {
		return nil, err
	}
	return New(ctx, Config{ID: a.ID, App: signer, Every: every})
}

// REST is the App for GitHub's REST API, whose calls go through h.
func (a App) REST(h *http.Client) (*rest.App, error) {
	signer, err := a.signer()
	if err != nil {
		return nil, err
	}
	return asks(signer, h), nil
}

func (a App) signer() (scaleset.JWTProvider, error) {
	key, err := signs(a.Key)
	if err != nil {
		return nil, err
	}
	return &scaleset.SignerJWTProvider{ClientID: a.ID, Signer: key}, nil
}

// asks is an App by whoever signs for it.
func asks(app scaleset.JWTProvider, h *http.Client) *rest.App {
	return rest.NewApp(func(ctx context.Context) (secret.Text, error) {
		signed, err := app.Token(ctx)
		return secret.Hide(signed), err
	}, h)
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
