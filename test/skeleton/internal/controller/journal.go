// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/hostnet"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/order"
)

// What a line of the journal may say.
const (
	Began    = "began"    // The job is known, and nothing is made yet.
	Self     = "self"     // The controller found its own container.
	Reached  = "reached"  // What GitHub's address answered.
	Networks = "networks" // The interfaces of the machine, when they changed.
	Routes   = "routes"   // The gateway read its rules back.
	Made     = "made"     // The capsule was made: its ID.
	Said     = "said"     // A word of the helper.
	Sent     = "sent"     // The credential is about to be sent.
	Lost     = "lost"     // The engine went away.
	Back     = "back"     // The engine answers again.
	Resumed  = "resumed"  // The controller began again with a job under way.
	Ended    = "ended"    // How the capsule ended.
	Heard    = "heard"    // What the witness heard.
	Removed  = "removed"  // What is left of the job after its removal.
	Failed   = "failed"   // What stopped the job.
	Done     = "done"     // Nothing more is done.
)

// Event is one line of the journal.
type Event struct {
	At   time.Time `json:"at"`
	What string    `json:"what"`

	Container string         `json:"container,omitempty"`
	Image     string         `json:"image,omitempty"`
	Code      *int           `json:"code,omitempty"`
	Word      *order.Word    `json:"word,omitempty"`
	Links     []hostnet.Link `json:"links,omitempty"`
	Tries     *Tries         `json:"tries,omitempty"`
	Left      []string       `json:"left,omitempty"`
	Detail    string         `json:"detail,omitempty"`
}

// Journal writes each event whole before the next thing is done, and says it
// aloud too.
type Journal struct {
	mutex sync.Mutex
	file  *os.File
	aloud io.Writer
}

// OpenJournal opens the journal of a state folder, and gives what is in it.
func OpenJournal(path string, aloud io.Writer) (*Journal, []Event, error) {
	past, err := ReadJournal(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, nil, err
	}
	return &Journal{file: file, aloud: aloud}, past, nil
}

// ReadJournal reads the whole lines of a journal. A last line with no end is
// one that was being written when the power went, and says nothing.
func ReadJournal(path string) ([]Event, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var events []Event
	for line := range bytes.Lines(text) {
		if !bytes.HasSuffix(line, []byte("\n")) {
			break
		}
		var event Event
		reader := json.NewDecoder(bytes.NewReader(line))
		reader.DisallowUnknownFields()
		if err := reader.Decode(&event); err != nil {
			return nil, fmt.Errorf("a line of the journal: %w", err)
		}
		events = append(events, event)
	}
	return events, nil
}

// Write keeps one event.
func (j *Journal) Write(event Event) error {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	event.At = time.Now().UTC()
	line, err := json.Marshal(event)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	if _, err := j.file.Write(line); err != nil {
		return fmt.Errorf("the journal: %w", err)
	}
	if err := j.file.Sync(); err != nil {
		return fmt.Errorf("the journal: %w", err)
	}
	_, _ = j.aloud.Write(line) //nolint:errcheck // the one that is kept is the one in the file
	return nil
}

// Close ends the journal. Each line of it was made sure of when it was
// written.
func (j *Journal) Close() error { return j.file.Close() }

// Find gives the first event of a kind.
func Find(events []Event, what string) (Event, bool) {
	for _, event := range events {
		if event.What == what {
			return event, true
		}
	}
	return Event{}, false
}
