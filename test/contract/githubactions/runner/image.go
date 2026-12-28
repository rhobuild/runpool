// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runner

import (
	"fmt"
	"os"
	"strings"
)

// Image gives the image that a Dockerfile begins from: GitHub's own, which one file of
// this repository names and Dependabot moves there.
func Image(dockerfile string) (string, error) {
	text, err := os.ReadFile(dockerfile)
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(string(text)) {
		if words := strings.Fields(line); len(words) > 1 && strings.EqualFold(words[0], "FROM") {
			return words[1], nil
		}
	}
	return "", fmt.Errorf("%s begins from no image", dockerfile)
}
