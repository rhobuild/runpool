// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"io"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/terminal"
)

// harmless writes for a person, and quotes whatever a terminal would obey but the ends of the lines.
type harmless struct{ to io.Writer }

func (h harmless) Write(text []byte) (int, error) {
	lines := strings.Split(string(text), "\n")
	for i, line := range lines {
		lines[i] = terminal.Plain(line)
	}
	if _, err := io.WriteString(h.to, strings.Join(lines, "\n")); err != nil {
		return 0, err
	}
	return len(text), nil
}
