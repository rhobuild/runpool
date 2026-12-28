// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"encoding/json"
	"maps"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/rhobuild/runpool/v2/tools/cell"
)

// The job that publishes takes from others the images, the files and the statement. It
// publishes nothing when they are not of one release that was proved whole.
func TestOnlyWhatTheStatementNamesIsPublished(t *testing.T) {
	for name, test := range map[string]struct {
		says  func(*Statement)
		of    func(*cell.Release)
		files func(map[string]string)
		want  string
	}{
		"all of it":                   {},
		"another tag":                 {of: func(r *cell.Release) { r.Version = "v2.0.1" }, want: "the statement is of "},
		"another commit":              {of: func(r *cell.Release) { r.Commit = "2222" }, want: "the statement is of "},
		"another controller":          {of: func(r *cell.Release) { r.Controller = r.Capsule }, want: "the statement is of "},
		"another capsule":             {of: func(r *cell.Release) { r.Capsule = r.Controller }, want: "the statement is of "},
		"a capsule that nobody named": {of: func(r *cell.Release) { r.Capsule = "" }, want: `"" is no image by its digest`},
		"no proof of a machine":       {says: func(s *Statement) { s.Engines = s.Engines[1:] }, want: "the statement has the machines "},
		"no proof of a job of GitHub": {says: func(s *Statement) { s.EndToEnd = cell.Facts{} }, want: "the statement has no end-to-end workload"},
		"a program of other bytes":    {files: func(f map[string]string) { f[program+"amd64"] = "ff" }, want: "the statement has the files "},
		"a file that nobody stated":   {files: func(f map[string]string) { f["runpool"] = "ff" }, want: "the statement has the files "},
		"a file that is not here":     {files: func(f map[string]string) { delete(f, "checksums.txt") }, want: "the statement has the files "},
	} {
		t.Run(name, func(t *testing.T) {
			text, err := stated(release, cell.All, whole(t))
			if err != nil {
				t.Fatal(err)
			}
			var says Statement
			if err := decode(text, &says); err != nil {
				t.Fatal(err)
			}
			of, files := release, maps.Clone(published)
			if test.says != nil {
				test.says(&says)
			}
			if test.of != nil {
				test.of(&of)
			}
			if test.files != nil {
				test.files(files)
			}
			if text, err = json.Marshal(says); err != nil {
				t.Fatal(err)
			}
			err = verified(text, of, cell.All, files)
			if err == nil && test.want != "" || err != nil && (test.want == "" || !strings.HasPrefix(err.Error(), test.want)) {
				t.Errorf("it says %v, want %s", err, test.want)
			}
		})
	}
	if err := verified([]byte(`{"judged": true}`), release, cell.All, published); err == nil || !strings.HasPrefix(err.Error(), "read the statement: ") {
		t.Errorf("a file of another form gives %v", err)
	}
}

func TestEachFileHasItsSum(t *testing.T) {
	got, err := sums(fstest.MapFS{"a": {Data: []byte("abc")}, "b": {}})
	want := map[string]string{"a": "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
		"b": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("it gives %v and %v", got, err)
	}
	if got, err := sums(fstest.MapFS{"folder/a": {}}); err == nil {
		t.Errorf("a folder gives %v", got)
	}
}
