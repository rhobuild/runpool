// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The stand-in for sqlc writes the queries of each store as its code, so it
// ends with an error when it is not given those of one of them.
func TestEachStoreIsCompared(t *testing.T) {
	const (
		module  = "module example.test/a\n\ngo 1.25\n"
		standIn = "package main\n\nimport \"os\"\n\nfunc main() {\n\tfor _, store := range []string{\"one\", \"two\"} {\n" +
			"\t\tbody, err := os.ReadFile(store + \"/query/a.sql\")\n\t\tif err != nil {\n\t\t\tpanic(err)\n\t\t}\n" +
			"\t\t_ = os.Mkdir(store+\"/code\", 0o700)\n\t\t_ = os.WriteFile(store+\"/code/a.sql.go\", body, 0o600)\n\t}\n}\n"
	)
	planted := plant(t, map[string]string{
		"go.mod": module, "tools/go.mod": module + "\ntool example.test/a/fake/sqlc\n", "fake/sqlc/main.go": standIn, "sqlc.yaml": "",
		"one/schema/a.sql": "", "one/query/a.sql": "new\n", "one/code/a.sql.go": "old\n", "one/code/gone.sql.go": "", "one/code/doc.go": "",
		"two/schema/a.sql": "", "two/query/a.sql": "new\n", "two/code/a.sql.go": "new\nold\n", "two/code/gone.sql.go": "", "two/code/doc.go": "",
	})
	v := planted.judgeStores(t.Context(), []store{
		{"one/schema", "one/query", "one/code", ".sql.go"},
		{"two/schema", "two/query", "two/code", ".sql.go"},
	})
	if v.err != nil {
		t.Fatal(v.err)
	}
	const remedy = "it is not what its generator writes: run go tool -modfile=tools/go.mod sqlc generate"
	same(t, shown(v.problems),
		"one/code/a.sql.go:1: "+remedy,
		"one/code/gone.sql.go: nothing generates it now: delete it",
		"two/code/a.sql.go:2: "+remedy,
		"two/code/gone.sql.go: nothing generates it now: delete it")
	if v.read != 4 {
		t.Errorf("it read %d files", v.read)
	}
}

// A store that is only in sqlc.yaml would have its code written and never
// compared.
func TestTheStoresAreThoseOfSQLC(t *testing.T) {
	body, err := os.ReadFile("../sqlc.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var written, listed []string
	for _, out := range regexp.MustCompile(`(?m)\bout:\s*(\S+)`).FindAllStringSubmatch(string(body), -1) {
		written = append(written, strings.Trim(out[1], `"'`))
	}
	for _, s := range stores {
		listed = append(listed, s.code)
	}
	same(t, listed, written...)
}
