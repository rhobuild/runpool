// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package protocol

import (
	"bufio"
	"context"
	"fmt"
	"io"
)

// Line waits for the one line of input that has what a program is told, of so many bytes at
// most. The wait ends too when the program is told to end: its input may stay open with nothing
// in it. A line with no end was cut, and what there is of it says nothing of its form.
func Line(ctx context.Context, in io.Reader, what string, limit int64) ([]byte, error) {
	type answer struct {
		line []byte
		err  error
	}
	came := make(chan answer, 1)
	go func() {
		line, err := bufio.NewReader(io.LimitReader(in, limit)).ReadBytes('\n')
		came <- answer{line, err}
	}()
	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("no %s came: %w", what, context.Cause(ctx))
	case a := <-came:
		if a.err != nil {
			return nil, fmt.Errorf("the %s did not come whole: %w after %d bytes", what, a.err, len(a.line))
		}
		return a.line, nil
	}
}
