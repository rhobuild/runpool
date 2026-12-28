// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"slices"
	"strings"
	"syscall"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// classify names what an error of Docker means and keeps its text: the name is
// for whoever decides, and the text for whoever reads. An error with no name here
// stays as it came.
func classify(err error) error {
	switch {
	case err == nil:
		return nil
	case cerrdefs.IsNotFound(err):
		return fmt.Errorf("%w: %w", engine.ErrNotFound, err)
	case cerrdefs.IsAlreadyExists(err), cerrdefs.IsConflict(err):
		return fmt.Errorf("%w: %w", engine.ErrAlreadyExists, err)
	case cerrdefs.IsUnavailable(err), lost(err):
		return fmt.Errorf("%w: %w", engine.ErrUnavailable, err)
	}
	return err
}

// ofDocker does the same for a call that ends with its context, and then gives the
// error of that context. One that ended with a cause of its own comes from the
// library as a connection that failed, and one that ended in the middle of the
// facts as a text.
func ofDocker(ctx context.Context, err error) error {
	ended := ctx.Err()
	if err == nil || ended == nil {
		return classify(err)
	}
	if errors.Is(err, ended) {
		return err
	}
	return fmt.Errorf("%w: %w", ended, err)
}

// ofRegistry is ofDocker for a question that Docker takes to a registry. There
// "unavailable" is the answer of the registry, which Docker was there to give, and so is
// that it was asked too often. What it says shows nothing of the login that it was asked
// with.
func ofRegistry(ctx context.Context, err error, login *engine.Login) error {
	switch {
	case cerrdefs.IsResourceExhausted(err):
		err = fmt.Errorf("%w: %w", engine.ErrLimited, err)
	case !cerrdefs.IsUnavailable(err) || lost(err):
		err = ofDocker(ctx, err)
	}
	return mute(err, login)
}

// muted is an error with another text, and what is under it answers for its kind.
type muted struct {
	error
	text string
}

func (m muted) Error() string { return m.text }
func (m muted) Unwrap() error { return m.error }

// mute hides a user and a password in the text of an error, as they were given and as
// an address has them: Docker may tell the one where it asked for a token, which names
// the user. A short one is hidden inside other words too, since the text may be hard to
// read and must not show it. So whoever calls says the name of the image before it.
func mute(err error, login *engine.Login) error {
	if login == nil {
		return err
	}
	var forms []string
	for _, one := range []secret.Text{login.User, login.Password} {
		if one.IsZero() {
			continue // it is between any two letters
		}
		text := one.Reveal()
		forms = append(forms, text, url.QueryEscape(text), url.PathEscape(text), url.User(text).String())
	}
	// The longest goes first, or a password that begins with the user would show its end.
	slices.SortFunc(forms, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	var pairs []string
	for _, form := range forms {
		pairs = append(pairs, form, secret.Text{}.String())
	}
	return muted{err, strings.NewReplacer(pairs...).Replace(err.Error())}
}

// ofObject is ofDocker for a call on what is there. There a conflict is how the
// thing is, such as in use or going already, and no name that is taken.
func ofObject(ctx context.Context, err error) error {
	if cerrdefs.IsConflict(err) {
		return err
	}
	return ofDocker(ctx, err)
}

// ofProgram is for a program that Docker began in a container, of which it knows no
// more once the container ended or Docker itself began again. That is another thing
// than a container that is not there.
func ofProgram(err error) error {
	if cerrdefs.IsNotFound(err) {
		return fmt.Errorf("%w: it knows no more of the program", engine.ErrUnavailable)
	}
	return err
}

// lost says whether Docker did not answer, or went away in the middle. A connection
// that the library hands over fails with an error of the network itself. What a
// registry does to Docker comes as a text, so it is none of these.
func lost(err error) bool {
	return client.IsErrConnectionFailed(err) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) ||
		errors.As(err, new(*net.OpError))
}

// ignoreNotFound takes what is there no more for removed, so that a cleanup which
// ran in part can end.
func ignoreNotFound(err error) error {
	if err == nil || cerrdefs.IsNotFound(err) {
		return nil
	}
	return err
}
