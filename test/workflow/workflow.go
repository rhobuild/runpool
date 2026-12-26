// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package workflow reads the workflows of this repository, for the tests that
// hold them. It reads their YAML as GitHub does, so a comment, an alias or
// another way to write the same value changes nothing of what a test sees.
package workflow

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"gopkg.in/yaml.v3"
)

// Workflow is one file, with the keys that the tests ask for.
type Workflow struct {
	Name        string
	On          Events
	Permissions Permissions
	Concurrency Concurrency
	Jobs        map[string]Job
	// Whole is every key and value, for a rule on a word that may be anywhere.
	Whole map[string]any `yaml:"-"`
}

// Job is one job by its identifier. Proceeds is its continue-on-error, and nil
// when it has none.
type Job struct {
	Name        string
	If          string
	Needs       Names
	Minutes     int `yaml:"timeout-minutes"`
	Machine     any `yaml:"runs-on"` // a label, a list of them or a group
	Proceeds    any `yaml:"continue-on-error"`
	Permissions Permissions
	Concurrency *Concurrency
	Strategy    struct {
		Matrix struct{ Include []map[string]any }
	}
	Steps []Step
	Uses  string            // the workflow that it calls, in place of steps
	With  map[string]string // what it gives to that one
}

// Step is one step of a job.
type Step struct {
	Name, If, Uses, Run string
	Proceeds            any `yaml:"continue-on-error"`
	Env, With           map[string]string
}

// Concurrency is the group in which a run or a job waits for the others.
type Concurrency struct {
	Group, Queue string
	Cancel       string `yaml:"cancel-in-progress"`
}

// Read gives each workflow of the repository at root, by the name of its file.
func Read(root string) (map[string]Workflow, error) {
	folder := filepath.Join(root, ".github", "workflows")
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	read := map[string]Workflow{}
	for _, entry := range entries {
		name := entry.Name()
		if suffix := filepath.Ext(name); suffix != ".yml" && suffix != ".yaml" {
			continue
		}
		text, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			return nil, err
		}
		if read[name], err = Parse(text); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	if len(read) == 0 {
		return nil, errors.New("the repository has no workflow")
	}
	return read, nil
}

// Parse reads the text of one workflow.
func Parse(text []byte) (Workflow, error) {
	var one Workflow
	if err := yaml.Unmarshal(text, &one); err != nil {
		return Workflow{}, err
	}
	return one, yaml.Unmarshal(text, &one.Whole)
}

// Events is what starts a workflow. GitHub takes the name of one, a list of
// names, or each name with what narrows it.
type Events map[string]Event

// Event has what narrows one that starts a workflow. Keys names all of it.
type Event struct {
	Keys                      []string
	Branches, Tags, Workflows Names
}

// UnmarshalYAML reads each of the three forms.
func (e *Events) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.MappingNode {
		return node.Decode((*map[string]Event)(e))
	}
	var names Names
	if err := node.Decode(&names); err != nil {
		return err
	}
	*e = Events{}
	for _, name := range names {
		(*e)[name] = Event{}
	}
	return nil
}

// UnmarshalYAML reads what an event has. A schedule has a list, whose lines
// narrow nothing.
func (e *Event) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(node.Content); i += 2 {
		e.Keys = append(e.Keys, node.Content[i].Value)
	}
	type plain Event
	return node.Decode((*plain)(e))
}

// Names is one name, or a list of them.
type Names []string

// UnmarshalYAML reads both forms.
func (n *Names) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*n = Names{node.Value}
		return nil
	}
	return node.Decode((*[]string)(n))
}

// Permissions is what the token may do: a mapping, or one word for all of it.
type Permissions struct {
	All string
	Of  map[string]string
}

// UnmarshalYAML reads both forms.
func (p *Permissions) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		return node.Decode(&p.All)
	}
	return node.Decode(&p.Of)
}

// Declared says whether the file has them. Where it does not, a setting of the
// repository decides, which no file holds.
func (p Permissions) Declared() bool { return p.All != "" || p.Of != nil }

// Writes says whether the token may write what the name is of.
func (p Permissions) Writes(name string) bool { return p.All == "write-all" || p.Of[name] == "write" }

// Written names each thing that the token may write.
func (p Permissions) Written() []string {
	if p.All == "write-all" {
		return []string{"everything"}
	}
	return slices.DeleteFunc(slices.Sorted(maps.Keys(p.Of)), func(name string) bool { return !p.Writes(name) })
}
