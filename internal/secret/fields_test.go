// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package secret

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"testing"
)

// TestNoFieldKeepsASecretAsText: an error or a log that prints the structure would show it. A field
// is known by the end of its name, and one of another name is for whoever reviews the change.
func TestNoFieldKeepsASecretAsText(t *testing.T) {
	apart := []string{
		"internal/secret",                  // the type itself
		"internal/githubactions/simulator", // what it gives opens nothing
		"tools/report-run",                 // a workflow runs it, and it shares nothing with the product
	}
	secrets := regexp.MustCompile(`(?i)(token|password|privatekey|secret|jitconfig|encoded)$`)
	tree := os.DirFS("../..")
	err := fs.WalkDir(tree, ".", func(file string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if slices.Contains(apart, file) {
			return fs.SkipDir
		}
		if path.Ext(file) != ".go" {
			return nil
		}
		source, err := fs.ReadFile(tree, file)
		if err != nil {
			return err
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, source, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			structure, is := node.(*ast.StructType)
			if !is {
				return true
			}
			for _, field := range structure.Fields.List {
				for _, name := range field.Names {
					if kept := types.ExprString(field.Type); secrets.MatchString(name.Name) && kept != "secret.Text" {
						t.Errorf("%s: the field %s is a %s, and a secret is a secret.Text wherever it is kept", file, name, kept)
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
