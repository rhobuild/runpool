// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"bytes"
	"encoding/json"
	"strings"
)

// live reads what go test -json says as it comes, and tells each line that a test says.
// It judges nothing: stream reads the whole once it is there.
type live struct {
	tells func(line string)
	part  []byte // a line whose end has not come
}

func (l *live) Write(chunk []byte) (int, error) {
	l.part = append(l.part, chunk...)
	for {
		line, rest, ends := bytes.Cut(l.part, []byte("\n"))
		if !ends {
			return len(chunk), nil
		}
		l.part = rest
		var e event
		if err := json.NewDecoder(bytes.NewReader(line)).Decode(&e); err == nil && e.Action == "output" {
			l.tells(strings.TrimRight(e.Output, "\n"))
		}
	}
}
