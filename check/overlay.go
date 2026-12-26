// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/rhobuild/runpool/v2/check/faults"
)

// chosen names the fault that a test program runs with, by its number, in the
// environment.
const chosen = "PLANTED_FAULT"

// placed is a fault and where it is in the tree.
type placed struct {
	faults.Fault
	number int
	line   int // of its old text
	body   *ast.BlockStmt
	result string // what its function gives, as it is written
	text   string // the body with the new text
}

// folder is that of the package whose test refuses the fault.
func (p placed) folder() string {
	if p.In != "" {
		return p.In
	}
	return path.Dir(p.File)
}

func (p placed) problem(what string, args ...any) problem {
	return problem{path: p.File, line: p.line, what: "the fault “" + p.Name + "”: " + fmt.Sprintf(what, args...)}
}

// find puts a fault at its place in the text of its file.
func (p *placed) find(text string, parsed *ast.File, set *token.FileSet) error {
	switch count := strings.Count(text, p.Old); {
	case p.Old == "" || count == 0:
		return fmt.Errorf("its old text is gone")
	case count > 1:
		return fmt.Errorf("its old text is there %d times", count)
	case p.Old == p.New:
		return fmt.Errorf("it changes nothing")
	}
	offset := func(at token.Pos) int { return set.PositionFor(at, false).Offset }
	from := strings.Index(text, p.Old)
	p.line = 1 + strings.Count(text[:from], "\n")
	for _, declared := range parsed.Decls {
		function, ok := declared.(*ast.FuncDecl)
		if !ok || function.Body == nil {
			continue
		}
		begin, end := offset(function.Body.Lbrace)+1, offset(function.Body.Rbrace)
		if from < begin || from+len(p.Old) > end {
			continue
		}
		if results := function.Type.Results; results != nil {
			p.result = text[offset(results.Pos()):offset(results.End())]
		}
		p.body = function.Body
		p.text = text[begin:from] + p.New + text[from+len(p.Old):end]
		return nil
	}
	return fmt.Errorf("its old text is not inside one function")
}

// plant writes in a folder the files that hold every fault at once, and gives
// what each one takes the place of, as the -overlay of go build wants it. A
// function with faults begins with one branch for each, which runs the body
// that the fault gives it. So a package is compiled once, whatever the number
// of its faults, and the environment says which of them a run has.
func (t *tree) plant(list []faults.Fault, folder string) (overlay map[string]string, good []placed, bad []problem, err error) {
	overlay = map[string]string{}
	byFile := map[string][]placed{}
	named := map[string]bool{}
	for i, fault := range list {
		p := placed{Fault: fault, number: i}
		if named[p.Name] {
			bad = append(bad, p.problem("the list has it twice"))
			continue
		}
		named[p.Name] = true
		byFile[p.File] = append(byFile[p.File], p)
	}
	apart := &tree{root: folder}
	write := func(name, text string) error {
		file := strconv.Itoa(len(overlay)) + ".go"
		overlay[t.path(name)] = apart.path(file)
		return apart.write(file, text)
	}
	for _, name := range slices.Sorted(maps.Keys(byFile)) {
		here := byFile[name]
		body, err := os.ReadFile(t.path(name))
		if err != nil {
			for _, p := range here {
				bad = append(bad, p.problem("its file is gone"))
			}
			continue
		}
		set := token.NewFileSet()
		parsed, err := parser.ParseFile(set, t.path(name), body, parser.SkipObjectResolution)
		if err != nil {
			return nil, nil, nil, err
		}
		text, found := string(body), here[:0]
		for _, p := range here {
			if err := p.find(text, parsed, set); err != nil {
				bad = append(bad, p.problem("%v", err))
				continue
			}
			found = append(found, p)
		}
		if len(found) == 0 {
			continue
		}
		good = append(good, found...)
		if err := write(name, t.branches(text, found, set)); err != nil {
			return nil, nil, nil, err
		}
		switched := path.Join(path.Dir(name), "planted_fault.go")
		if overlay[t.path(switched)] == "" {
			if err := write(switched, "package "+parsed.Name.Name+"\n\nimport \"os\"\n\nvar plantedFault = os.Getenv(\""+chosen+"\")\n"); err != nil {
				return nil, nil, nil, err
			}
		}
	}
	slices.SortFunc(good, func(a, b placed) int { return a.number - b.number })
	return overlay, good, bad, nil
}

// branches gives the text of a file with its faults in it. The orders //line
// keep the lines of the file for what a compiler or a panic says of it, and
// give each fault a name of its own there.
func (t *tree) branches(text string, here []placed, set *token.FileSet) string {
	here = slices.Clone(here)
	slices.SortStableFunc(here, func(a, b placed) int { return int(a.body.Lbrace - b.body.Lbrace) })
	var b strings.Builder
	at := 0
	for _, p := range here {
		begin := set.PositionFor(p.body.Lbrace, false)
		b.WriteString(text[at : begin.Offset+1])
		at = begin.Offset + 1
		call, after := "return func() "+p.result, "()"
		if p.result == "" {
			call, after = "func()", "(); return"
		}
		fmt.Fprintf(&b, "if plantedFault == \"%d\" { %s {\n//line %s.fault%d:%d\n%s}%s }\n//line %s:%d\n",
			p.number, call, t.path(p.File), p.number, begin.Line, p.text, after, t.path(p.File), begin.Line)
	}
	b.WriteString(text[at:])
	return b.String()
}
