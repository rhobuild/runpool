// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package result

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
)

// The answers of a line.
const (
	Yes      = "yes"
	No       = "no"
	Told     = "told"
	Unjudged = "not judged"
)

// Line is one answer.
type Line struct {
	Name   string `json:"name"`
	Answer string `json:"answer"`
	Detail string `json:"detail"`
}

// ErrNoControl is in an error that proves nothing: what had to work for the
// question to have an answer did not.
var ErrNoControl = errors.New("nothing is judged")

// Of makes a line from how a question ended.
func Of(name, detail string, err error) Line {
	switch {
	case err == nil:
		return Line{Name: name, Answer: Yes, Detail: detail}
	case errors.Is(err, ErrNoControl):
		return Line{Name: name, Answer: Unjudged, Detail: err.Error()}
	}
	return Line{Name: name, Answer: No, Detail: err.Error()}
}

// File is where lines are kept, each whole before the next thing is done.
type File struct {
	mutex sync.Mutex
	file  *os.File
}

// Create opens a file of lines and adds to what it has.
func Create(path string) (*File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return &File{file: file}, nil
}

// Write keeps one value as a line.
func (f *File) Write(value any) error {
	line, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f.mutex.Lock()
	defer f.mutex.Unlock()
	if _, err := f.file.Write(append(line, '\n')); err != nil {
		return err
	}
	return f.file.Sync()
}

// Close ends the file. Each line of it was made sure of.
func (f *File) Close() error { return f.file.Close() }

// Read reads a file of lines of one kind. A line that was cut says nothing.
func Read[T any](path string) ([]T, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var all []T
	for line := range bytes.Lines(text) {
		if !bytes.HasSuffix(line, []byte("\n")) {
			break
		}
		var one T
		reader := json.NewDecoder(bytes.NewReader(line))
		reader.DisallowUnknownFields()
		if err := reader.Decode(&one); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		all = append(all, one)
	}
	return all, nil
}

// Verdict is what the lines of one cell come to.
type Verdict struct {
	// Wrong says each reason why the cell does not pass, and Partial that
	// something was not judged: a missing line, or one with no control.
	Wrong   []string
	Partial bool
}

// Passes says whether everything was asked and everything held.
func (v Verdict) Passes() bool { return len(v.Wrong) == 0 }

// Judge compares the lines with all that is asked. A line that is missing,
// that nobody asked for or that stands twice is wrong: each means that the
// program that writes and the one that reads are not of one mind.
func Judge(asked []Asked, lines []Line) Verdict {
	var v Verdict
	found := make(map[string][]Line)
	for _, line := range lines {
		found[line.Name] = append(found[line.Name], line)
	}
	for _, one := range asked {
		wanted, answers := Yes, found[one.Name]
		if one.Told {
			wanted = Told
		}
		delete(found, one.Name)
		switch {
		case len(answers) == 0:
			v.Wrong = append(v.Wrong, one.Name+": the line is missing")
			v.Partial = true
		case len(answers) > 1:
			v.Wrong = append(v.Wrong, fmt.Sprintf("%s: %d lines", one.Name, len(answers)))
		case answers[0].Answer != wanted:
			v.Wrong = append(v.Wrong, fmt.Sprintf("%s: %s: %s", one.Name, answers[0].Answer, answers[0].Detail))
			v.Partial = v.Partial || answers[0].Answer != No
		case strings.TrimSpace(answers[0].Detail) == "":
			v.Wrong = append(v.Wrong, one.Name+": it does not say what was seen")
			v.Partial = true
		}
	}
	for _, line := range lines {
		if _, unknown := found[line.Name]; unknown {
			v.Wrong = append(v.Wrong, line.Name+": nobody asked for this line")
			delete(found, line.Name)
		}
	}
	return v
}

// Table writes the lines for a person, in the order in which they are asked.
func Table(asked []Asked, lines []Line) string {
	var b strings.Builder
	b.WriteString("| Asked | Answer | What was seen |\n| --- | --- | --- |\n")
	for _, one := range asked {
		answer, detail := "missing", ""
		for _, line := range lines {
			if line.Name == one.Name {
				answer, detail = line.Answer, line.Detail
			}
		}
		detail = strings.NewReplacer("|", "\\|", "\n", " ").Replace(detail)
		fmt.Fprintf(&b, "| `%s`: %s | %s | %s |\n", one.Name, one.What, answer, detail)
	}
	return b.String()
}

// String says the verdict for a person.
func (v Verdict) String() string {
	if v.Passes() {
		return "Everything was asked, and everything holds."
	}
	return "This cell does not pass:\n\n- " + strings.Join(v.Wrong, "\n- ")
}
