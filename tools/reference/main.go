// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command reference writes docs/cli.md, the page of the commands of version 2, from the texts that the
// program prints itself. It runs in the folder of the tree:
//
//	go run ./tools/reference
package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
	"github.com/rhobuild/runpool/v2/internal/command"
)

const head = `<!-- "go run ./tools/reference" writes this page. Its texts are those of internal/command: change them there. -->

# Command reference

This is what ` + "`runpool --help` and `runpool COMMAND --help`" + ` of version 2 print.

`

func main() {
	err := os.MkdirAll("docs", 0o755)
	if err == nil {
		err = atomicfile.Replace("docs/cli.md", []byte(page(command.Command{}.Tree())), 0o644, -1, -1)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "reference:", err)
		os.Exit(1)
	}
}

// page has the program first and then each command, in the order of the help.
func page(program *cobra.Command) string {
	var text strings.Builder
	text.WriteString(head + said(program))
	for _, one := range program.Commands() {
		fmt.Fprintf(&text, "\n## %s\n\n%s", one.Name(), said(one))
	}
	return text.String()
}

// said gives the two parts of a help: what the command does, and its usage with the options, which has columns.
func said(command *cobra.Command) string {
	command.InitDefaultHelpFlag() // Cobra adds it as the command runs.
	return prose(command.Long) + "\n\n```text\n" + strings.TrimSpace(command.UsageString()) + "\n```\n"
}

// marks are what Markdown would take for its own in a sentence, also where a line of it begins, as with the
// end of "it ends with 1." An address is found first, since a backslash would become a part of it.
var marks = regexp.MustCompile("https?://\\S+|[\\\\`*_~<\\[&]|\n[#>]|\n1[.)]")

// literal has a reader of Markdown see a mark as it is.
func literal(mark string) string {
	if strings.HasPrefix(mark, "http") {
		return mark
	}
	last := len(mark) - 1
	return mark[:last] + `\` + mark[last:]
}

// prose gives a text as Markdown. What stands four spaces in is a command to type, for Markdown too.
func prose(text string) string {
	parts := strings.Split(strings.TrimSpace(text), "\n\n")
	for i, part := range parts {
		if !strings.HasPrefix(part, "    ") {
			parts[i] = marks.ReplaceAllStringFunc(part, literal)
		}
	}
	return strings.Join(parts, "\n\n")
}
