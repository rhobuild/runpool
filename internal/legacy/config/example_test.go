// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"os"
	"strings"
	"testing"
)

// TestTheExampleWorkflowReachesTheExampleDeployment: whoever copies both gets a job that
// runs. A label that no tier serves is valid in each file, and its job waits for ever.
func TestTheExampleWorkflowReachesTheExampleDeployment(t *testing.T) {
	c, err := LoadFile("../../../deploy/compose/config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	served := map[string]bool{}
	for _, target := range c.Targets {
		for _, tier := range target.Tiers {
			served[tier.ScaleSetName] = true
		}
	}
	workflow, err := os.ReadFile("../../../deploy/workflows/example.yml")
	if err != nil {
		t.Fatal(err)
	}
	jobs := 0
	for line := range strings.Lines(string(workflow)) {
		label, asks := strings.CutPrefix(line, "    runs-on: ")
		if !asks {
			continue
		}
		jobs++
		if label = strings.TrimSpace(label); !served[label] {
			t.Errorf("a job of the example workflow asks for %s, and the example deployment serves %v", label, served)
		}
	}
	if jobs == 0 {
		t.Error("the example workflow has no job that says runs-on, so this proves nothing")
	}
}
