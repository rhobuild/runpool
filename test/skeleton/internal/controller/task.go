// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package controller makes one job run, from the closed network to the last
// container removed, and tells each step in a journal that outlives it.
package controller

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/strict"
)

// Where the controller finds what it is given, and keeps what it must not
// forget.
const (
	TaskPath = "/etc/runpool/task.json"
	State    = "/var/lib/runpool"
)

// Labels are how what belongs to Runpool is found again.
const (
	// Own is on the controller's container. It is what makes sure that the
	// container it takes for its own is.
	Own = "io.runpool.skeleton=controller"
	// jobLabel names the job on all that goes with it, and Kept is on what
	// a controller makes and does not take away with a job.
	jobLabel = "io.runpool.skeleton.job"
	Kept     = "io.runpool.skeleton.kept"
)

// JobLabel is the label of all that goes with a job.
func JobLabel(name string) string { return jobLabel + "=" + name }

// Name is what a part of a job is called at the engine.
func Name(job, part string) string { return "runpool-skeleton-" + job + "-" + part }

// Task is the one job that this controller runs, in the place of what
// GitHub would send.
type Task struct {
	Name string `json:"name"`
	// Image is the one of the capsule, and Lane the volume of its cache.
	Image string `json:"image"`
	Lane  string `json:"lane"`
	// Aside puts our iptables beside the job and not before Docker's eyes,
	// so that the Docker inside takes the one of the image.
	Aside bool `json:"aside,omitempty"`
	// Silent sends no credential.
	Silent bool `json:"silent,omitempty"`
	// Watch answers what the controller's own network lets it do.
	Watch bool `json:"watch,omitempty"`
	// Patience and Limit are seconds: how long the capsule waits for its
	// credential, and how long the job has.
	Patience int      `json:"patience"`
	Limit    int      `json:"limit"`
	Plan     job.Plan `json:"plan"`
}

// ReadTask reads the task and refuses a field that it does not know.
func ReadTask(path string) (Task, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return Task{}, err
	}
	var t Task
	if err := strict.Decode(text, &t); err != nil {
		return Task{}, fmt.Errorf("%s: %w", path, err)
	}
	if t.Name == "" || t.Image == "" || t.Lane == "" || t.Patience <= 0 || t.Limit <= 0 {
		return Task{}, errors.New("the task lacks its name, its image, its lane or a limit of time")
	}
	return t, nil
}

func (t Task) limit() time.Duration { return time.Duration(t.Limit) * time.Second }
