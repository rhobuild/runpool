// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package architecture

import (
	"slices"
	"strings"
	"testing"
)

// mayImportTheClient has each package that may import the client that GitHub
// publishes, and why.
var mayImportTheClient = map[string]string{
	adapter:                                 "it gives the others types of ours",
	module + "/test/contract/githubactions": "it asks GitHub what the client itself does",
}

// TestOnePackageImportsTheClientOfGitHub: whoever imports the client has to know
// its limits, its repetitions and its errors, which a new version may change. So
// the adapter alone does, and the layers that make one get no more than it gives.
func TestOnePackageImportsTheClientOfGitHub(t *testing.T) {
	for _, wrong := range importersOf(importGraph(t), upstream, mayImportTheClient) {
		t.Errorf("%s; it is for these alone, and what another package needs comes from the adapter: %v", wrong, mayImportTheClient)
	}
}

// TestEachOtherImporterIsTold judges the rule by graphs that break it, and by two
// that do not.
func TestEachOtherImporterIsTold(t *testing.T) {
	const library, one, suite = "example.test/library", "internal/one", "test/suite"
	allowed := map[string]string{one: "it is the one", suite: "it tries the library"}
	for name, tc := range map[string]struct {
		pkg     string
		imports []string
		want    []string
	}{
		"nobody else":                {"internal/app", []string{"fmt", one}, nil},
		"a library of a longer name": {"internal/app", []string{library + "2"}, nil},
		"a layer that makes the one": {"internal/app", []string{one, library}, []string{"internal/app imports example.test/library"}},
		"a package of the library":   {"internal/app", []string{library + "/listener"}, []string{"internal/app imports example.test/library/listener"}},
		"another suite, twice":       {"test/other", []string{library, library + "/listener", library}, []string{"test/other imports example.test/library", "test/other imports example.test/library/listener"}},
		"one that may and does not":  {suite, []string{"fmt"}, []string{"test/suite does not import example.test/library"}},
	} {
		t.Run(name, func(t *testing.T) {
			graph := map[string][]string{one: {library}, suite: {one, library}}
			graph[tc.pkg] = tc.imports
			if got := importersOf(graph, library, allowed); !slices.Equal(got, tc.want) {
				t.Errorf("told %q; want %q", got, tc.want)
			}
		})
	}
}

// importersOf tells each package that imports the library, or a package of it,
// and may not. It also tells each one that may and does not, or the list would
// keep a permission that nobody uses.
func importersOf(graph map[string][]string, library string, allowed map[string]string) []string {
	ofIt := func(imported string) bool {
		return imported == library || strings.HasPrefix(imported, library+"/")
	}
	var wrong []string
	for importer, imports := range graph {
		if _, may := allowed[importer]; may {
			continue
		}
		for _, imported := range imports {
			if ofIt(imported) {
				wrong = append(wrong, importer+" imports "+imported)
			}
		}
	}
	for importer := range allowed {
		if !slices.ContainsFunc(graph[importer], ofIt) {
			wrong = append(wrong, importer+" does not import "+library)
		}
	}
	slices.Sort(wrong)
	return slices.Compact(wrong) // a package and its tests may import it twice
}
