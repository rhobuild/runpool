// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package protocol holds what the controller and the helper of a job say to each
// other: the order that is copied beside the helper before it starts, and the
// words that the helper says back. It is apart from the helper, so that the
// controller does not link the code that prepares a capsule.
package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"path"
	"time"
)

// Version is the one form of the order that this helper takes.
const Version = 1

// Where things lie inside a capsule.
const (
	Path       = "/runpool/order.json"
	HelperPath = "/runpool/helper"
	// BinFolder holds Runpool's iptables, where the Docker inside finds it
	// before that of the image.
	BinFolder = "/runpool/bin"
)

// ListenerName is the program of GitHub's runner that asks for a job, and its process.
const ListenerName = "Runner.Listener"

// Order is everything that a helper is told about its job. The helper takes
// nothing from its own environment, where a variable of the image could speak
// to it.
type Order struct {
	Version int `json:"version"`
	// Gateway is the only neighbour of the capsule: its default route and its
	// server of names. It is an address of IPv4.
	Gateway netip.Addr `json:"gateway"`
	// User is the one of the image, as Docker takes it: a name or a number,
	// alone or with :GROUP.
	User string `json:"user"`
	// Folder is the one of the image, where the runner is.
	Folder string `json:"folder"`
	// Variables are those of the image, each as NAME=value.
	Variables []string `json:"variables"`
	// Runner is the command that takes the credential and does the job.
	Runner []string `json:"runner"`
	// Listener is the program of the image that says the runner's version.
	Listener string `json:"listener"`
	// Cache is the folder that outlives the job, or nothing.
	Cache string `json:"cache,omitempty"`
	// Wait is how many seconds the helper waits for the credential.
	Wait int `json:"wait"`
}

// Patience is how long the helper waits for the credential.
func (o Order) Patience() time.Duration { return time.Duration(o.Wait) * time.Second }

// Encode writes an order that Decode takes.
func (o Order) Encode() ([]byte, error) {
	if err := o.check(); err != nil {
		return nil, err
	}
	return json.Marshal(o)
}

// Decode reads an order. A field that it does not know is an error and not a
// silence, since the one who wrote it counts on it.
func Decode(text []byte) (Order, error) {
	var o Order
	if err := Take(text, Version, &o); err != nil {
		return Order{}, fmt.Errorf("the order: %w", err)
	}
	if err := o.check(); err != nil {
		return Order{}, err
	}
	return o, nil
}

// ErrForm is what is wrong with a text that is not of the form that it was read as.
var ErrForm = errors.New("it is of another form")

// Take reads a text of the controller whose form has a version. A field that the form does
// not have is an error, and so is another version.
func Take(text []byte, version int, form any) error {
	// The version goes first and alone: a later one may have other fields, and
	// what is wrong then is the version and not the first of them.
	var first struct {
		Version int `json:"version"`
	}
	if err := json.NewDecoder(bytes.NewReader(text)).Decode(&first); err != nil {
		return fmt.Errorf("%w: %w", ErrForm, err)
	}
	if first.Version != version {
		return fmt.Errorf("%w: version %d, and this helper takes %d", ErrForm, first.Version, version)
	}
	if err := strict(text, form); err != nil {
		return fmt.Errorf("%w: %w", ErrForm, err)
	}
	return nil
}

func (o Order) check() error {
	switch {
	case o.Version != Version:
		return fmt.Errorf("the order has version %d, and not %d", o.Version, Version)
	case !o.Gateway.Is4():
		return fmt.Errorf("the order names no IPv4 gateway: %q", o.Gateway)
	case o.User == "":
		return errors.New("the order names no user")
	case !path.IsAbs(o.Folder):
		return fmt.Errorf("the order's folder is not a whole path: %q", o.Folder)
	case len(o.Runner) == 0 || !path.IsAbs(o.Runner[0]):
		return fmt.Errorf("the order's runner is not a whole path: %q", o.Runner)
	case !path.IsAbs(o.Listener):
		return fmt.Errorf("the order's listener is not a whole path: %q", o.Listener)
	case o.Cache != "" && !path.IsAbs(o.Cache):
		return fmt.Errorf("the order's cache is not a whole path: %q", o.Cache)
	case o.Wait <= 0:
		return fmt.Errorf("the order waits %d seconds for the credential", o.Wait)
	}
	return nil
}

// strict reads one JSON value, and refuses a field that the form does not have
// and anything after the value.
func strict(text []byte, form any) error {
	reader := json.NewDecoder(bytes.NewReader(text))
	reader.DisallowUnknownFields()
	if err := reader.Decode(form); err != nil {
		return err
	}
	if _, err := reader.Token(); !errors.Is(err, io.EOF) {
		return errors.New("there is more than one value")
	}
	return nil
}
