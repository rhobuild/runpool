// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"os"
	"testing"
)

// TestTheExamplesLoad with nothing to tell: the one that is delivered, and the one that has every field.
func TestTheExamplesLoad(t *testing.T) {
	for _, path := range []string{"testdata/everything.yaml", "../../deploy/compose/config.yaml"} {
		file, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		accepted(t, judged{file: string(file)})
	}
}
