// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// misplaced is what a line of a commit's text may not begin with: there GitHub
// puts the signature of the commit that it writes in the wrong place. It also
// breaks the lines of a description anew, so the word is refused wherever a
// space or the end of a line is on both of its sides.
var misplaced = regexp.MustCompile(`(?:^|\s)committer\s`)

// change is what GitHub tells a run of the change that started it.
type change struct {
	PullRequest struct{ Title, Body string } `json:"pull_request"`
	MergeGroup  struct {
		HeadCommit struct{ Message string } `json:"head_commit"`
	} `json:"merge_group"`
}

// judgeMessage reads the text of the commit that a change lands as: the title
// and the description of its pull request, and in the merge queue the commit
// itself, since a description may change after its checks.
func judgeMessage(context.Context, *tree, asked) verdict {
	return messageOf(os.Getenv("GITHUB_EVENT_NAME"), os.Getenv("GITHUB_EVENT_PATH"))
}

func messageOf(name, file string) verdict {
	v := verdict{unit: "messages"}
	if name != "pull_request" && name != "merge_group" {
		v.waits = []string{"the title and the description of a change, which its pull request alone has"}
		return v
	}
	told, err := readEvent(file)
	if err != nil {
		v.err = err
		return v
	}
	text := told.MergeGroup.HeadCommit.Message
	if name == "pull_request" && told.PullRequest.Title != "" {
		text = told.PullRequest.Title + "\n\n" + told.PullRequest.Body
	}
	if text == "" {
		v.err = fmt.Errorf("the event %s has no text of a commit", name)
		return v
	}
	v.read = 1
	text += "\n"
	for _, at := range misplaced.FindAllStringIndex(text, -1) {
		word := at[0] + strings.Index(text[at[0]:at[1]], "committer")
		v.add(problem{
			path: "the text of the commit",
			line: 1 + strings.Count(text[:word], "\n"),
			what: "`committer` and a space may begin a line of it, and GitHub then signs it wrong: use another word, or put it in backticks",
			detail: []string{
				"The first line is the title, and the description begins at the third.",
				"A run that is started again reads the text of before: after the correction push a commit, or close the pull request and open it again.",
			},
		})
	}
	return v
}

func readEvent(file string) (told change, err error) {
	from, err := os.Open(file)
	if err != nil {
		return told, fmt.Errorf("read the event: %w", err)
	}
	err = json.NewDecoder(from).Decode(&told)
	if err := cmp.Or(err, from.Close()); err != nil {
		return told, fmt.Errorf("read the event: %w", err)
	}
	return told, nil
}
