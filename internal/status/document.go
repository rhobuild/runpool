// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package status makes the document that says how an instance is, and writes it for a program or for a person.
package status

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/rhobuild/runpool/v2/internal/state"
)

// Version is that of the document. It is another one once a field leaves, a meaning changes or a state is
// new, and not for a field or a code more. docs/reference/status-v3.schema.json says what each field is.
const Version = 3

// Document is how an instance is. What is a pointer is null when it is not known or is not there, and a
// list is never null.
type Document struct {
	SchemaVersion   int              `json:"schemaVersion"`
	Version         string           `json:"version"`
	Instance        *string          `json:"instance"`
	TakenAt         time.Time        `json:"takenAt"`
	Controller      Controller       `json:"controller"`
	Config          Config           `json:"config"`
	Attention       []Attention      `json:"attention"`
	Host            *Host            `json:"host"`
	RunnerImages    []RunnerImage    `json:"runnerImages"`
	ScaleSets       []ScaleSet       `json:"scaleSets"`
	UnservedTargets []UnservedTarget `json:"unservedTargets"`
	Runners         []Runner         `json:"runners"`
	History         History          `json:"history"`
	CacheVolumes    []CacheVolume    `json:"cacheVolumes"`
	Loops           []Loop           `json:"loops"`
}

// Controller is whether one runs.
type Controller string

const (
	NeverStarted Controller = "never_started"
	Stopped      Controller = "stopped"
	Running      Controller = "running"
)

// Config is the configuration as it is now.
type Config struct {
	Path     string   `json:"path"`
	Valid    bool     `json:"valid"`
	Errors   []string `json:"errors"`
	Warnings []string `json:"warnings"`
}

// Attention is one thing that needs a person.
type Attention struct {
	Code    string     `json:"code"`
	About   *string    `json:"about"`
	Message string     `json:"message"`
	Since   *time.Time `json:"since"`
}

// Host is the machine.
type Host struct {
	Engine      *Engine    `json:"engine"`
	Isolation   *Isolation `json:"isolation"`
	NanoCPUs    Amount     `json:"nanoCPUs"`
	MemoryBytes Amount     `json:"memoryBytes"`
	SwapBytes   Amount     `json:"swapBytes"`
	Disks       Disks      `json:"disks"`
	Admission   Admission  `json:"admission"`
}

// Engine is what runs the containers.
type Engine struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Supported   bool   `json:"supported"`
	Floor       string `json:"floor"`
	LiveRestore bool   `json:"liveRestore"`
}

// Isolation is the last check of whether the machine keeps a job in.
type Isolation struct {
	Mode      string    `json:"mode"`
	CheckedAt time.Time `json:"checkedAt"`
	Failures  []string  `json:"failures"`
	Unheard   []string  `json:"unheard"`
}

// Amount is how much there is of something, how much of it no job gets, and how much the runners have.
type Amount struct {
	Total    *int64 `json:"total"`
	Reserved *int64 `json:"reserved"`
	Used     int64  `json:"used"`
}

// Disks are the file systems, as they last could be measured.
type Disks struct {
	MeasuredAt  *time.Time   `json:"measuredAt"`
	Error       *Failure     `json:"error"`
	FileSystems []state.Disk `json:"fileSystems"`
}

// Failure is what fails and has no code.
type Failure struct {
	Message string    `json:"message"`
	Since   time.Time `json:"since"`
}

// Admission is whether a new runner may start, and why not.
type Admission struct {
	State     state.AdmissionState `json:"state"`
	Code      *string              `json:"code"`
	Message   *string              `json:"message"`
	ChangedAt *time.Time           `json:"changedAt"`
}

// RunnerImage is one that jobs run in, or that waits to be it, or was it.
type RunnerImage struct {
	Reference       string           `json:"reference"`
	Digest          string           `json:"digest"`
	Profiles        []string         `json:"profiles"`
	State           state.ImageState `json:"state"`
	Error           *state.ErrorInfo `json:"error"`
	RunnerVersion   *string          `json:"runnerVersion"`
	RunnerEOLAt     *time.Time       `json:"runnerEOLAt"`
	RunnerEOLSource *state.EOLSource `json:"runnerEOLSource"`
}

// ScaleSet is one that is not retired.
type ScaleSet struct {
	ID            int64               `json:"id"`
	GitHubID      *int                `json:"githubID"`
	Name          string              `json:"name"`
	URL           string              `json:"url"`
	RunnerGroup   *string             `json:"runnerGroup"`
	Profile       string              `json:"profile"`
	Labels        []Label             `json:"labels"`
	State         state.ScaleSetState `json:"state"`
	Error         *state.ErrorInfo    `json:"error"`
	LastContactAt *time.Time          `json:"lastContactAt"`
	AssignedJobs  *int                `json:"assignedJobs"`
	Runners       int                 `json:"runners"`
	FitsNow       *int                `json:"fitsNow"`
}

// Label is a word by which jobs ask for a scale set.
type Label struct {
	Name            string     `json:"name"`
	LastRequestedAt *time.Time `json:"lastRequestedAt"`
}

// UnservedTarget is an address of the configuration with no scale set.
type UnservedTarget struct {
	URL         string          `json:"url"`
	RunnerGroup *string         `json:"runnerGroup"`
	Error       state.ErrorInfo `json:"error"`
}

// Runner is one runner, with its job.
type Runner struct {
	Name        string            `json:"name"`
	Purpose     state.Purpose     `json:"purpose"`
	ScaleSetID  *int64            `json:"scaleSetID"`
	URL         *string           `json:"url"`
	Profile     string            `json:"profile"`
	State       state.RunnerState `json:"state"`
	Job         *Job              `json:"job"`
	CreatedAt   time.Time         `json:"createdAt"`
	FirstBusyAt *time.Time        `json:"firstBusyAt"`
	FinishedAt  *time.Time        `json:"finishedAt"`
	ExitCode    *int              `json:"exitCode"`
	StopReason  *string           `json:"stopReason"`
}

// Job is a job as GitHub names it.
type Job struct {
	Repository string   `json:"repository"`
	Name       string   `json:"name"`
	RunID      int64    `json:"runID"`
	Labels     []string `json:"labels"`
	Result     *string  `json:"result"`
}

// LastJobs is how many jobs of the history are told one by one.
const LastJobs = 50

// History is of the runners that are over and had a job: the last of them, and how many the state has.
type History struct {
	Total int      `json:"total"`
	Last  []Runner `json:"last"`
}

// CacheVolume is what the jobs of one repository leave for the next ones.
type CacheVolume struct {
	Name       string    `json:"name"`
	URL        string    `json:"url"`
	Runner     *string   `json:"runner"`
	LastUsedAt time.Time `json:"lastUsedAt"`
	Retiring   bool      `json:"retiring"`
}

// Loop is a part of the controller that gives a sign of life.
type Loop struct {
	Name            state.LoopName `json:"name"`
	LastHeartbeatAt *time.Time     `json:"lastHeartbeatAt"`
	Error           *Failure       `json:"error"`
}

// WriteJSON writes the document as its schema has it. Some of its texts were written by a job, and a person
// may read them in a terminal, so what that one would obey is written by its number.
func (d Document) WriteJSON(to io.Writer) error {
	var text strings.Builder
	e := json.NewEncoder(&text)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	if err := e.Encode(d); err != nil {
		return err
	}
	var plain []byte
	for _, r := range text.String() {
		if r == '\n' || unicode.IsPrint(r) {
			plain = utf8.AppendRune(plain, r)
			continue
		}
		for _, half := range utf16.AppendRune(nil, r) {
			plain = fmt.Appendf(plain, `\u%04x`, half)
		}
	}
	_, err := to.Write(plain)
	return err
}
