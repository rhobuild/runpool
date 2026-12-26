// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package job is what stands in the place of GitHub's runner: it takes its
// orders from the credential of one run, as the runner does, starts a worker
// and does the fixed steps of the trial with the Docker of its capsule.
package job

import (
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/rhobuild/runpool/v2/internal/helper"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/strict"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/witness"
)

// The things that a stand-in may be told to do.
const (
	Steps = "steps" // The fixed steps, each with its evidence.
	Rules = "rules" // The networks and ports whose firewall rules are compared.
	Hold  = "hold"  // A container that lives and tells it, second by second.
)

// Folder is where the cache lane of a job stands, and where the stand-in
// leaves its evidence: it is all that outlives a job.
const Folder = "/cache"

// Where a capsule of this trial holds what no other has.
const (
	// AsideFolder holds our iptables when Docker is not to find it.
	AsideFolder = "/runpool/aside"
	// StandInPath has the name of the runner's listener. The helper asks a runner
	// to end only when it sees a process of that name.
	StandInPath = "/runpool/" + helper.ListenerName
)

// Plan is what a stand-in is told. It travels as the credential, so nothing
// at all happens unless the credential arrives.
type Plan struct {
	Do string `json:"do"`
	// Seconds is how long Hold lasts.
	Seconds int `json:"seconds,omitempty"`
	// Exit is the code that the stand-in ends with when it did all.
	Exit int `json:"exit"`
	// Closed is an address of the machine, which no job reaches.
	Closed string `json:"closed,omitempty"`
	// Tries are the numbers that the witness of the controller waits for.
	Tries []witness.Try `json:"tries,omitempty"`
}

// Credential writes a plan as one word with no space, which is the form of
// the credential that GitHub gives.
func (p Plan) Credential() (string, error) {
	text, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(text), nil
}

// ReadCredential reads what Credential wrote.
func ReadCredential(word string) (Plan, error) {
	text, err := base64.StdEncoding.DecodeString(word)
	if err != nil {
		return Plan{}, fmt.Errorf("the credential: %w", err)
	}
	var p Plan
	if err := strict.Decode(text, &p); err != nil {
		return Plan{}, fmt.Errorf("the credential: %w", err)
	}
	return p, nil
}
