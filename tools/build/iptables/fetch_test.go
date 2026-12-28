// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package iptables

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
)

// answers is a network in which each address has one answer.
type answers map[string]string

func (a answers) RoundTrip(request *http.Request) (*http.Response, error) {
	body, ok := a[request.URL.String()]
	if !ok {
		return &http.Response{StatusCode: http.StatusNotFound, Status: "404 Not Found", Body: http.NoBody}, nil
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func sumOf(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// made is a source that a test makes up, by its content.
func made(name, content string) Source {
	return Source{Name: name, Version: "1.0", URL: "https://author.example/" + name + "-1.0.tar.gz", SHA256: sumOf([]byte(content))}
}

func TestASourceIsItsChecksum(t *testing.T) {
	const right, wrong = "the archive", "another archive"
	source := made("part", right)
	author, second := source.URL, mirror+"part-1.0.tar.gz"
	for _, test := range []struct {
		name string
		net  answers
		want string
	}{
		{"the author answers", answers{author: right}, right},
		{"the author does not answer", answers{second: right}, right},
		{"the author has other bytes", answers{author: wrong, second: right}, right},
		{"both have other bytes", answers{author: wrong, second: wrong}, ""},
	} {
		synctest.Test(t, func(t *testing.T) {
			got, err := fetch(t.Context(), &http.Client{Transport: test.net}, source)
			if string(got) != test.want || (err == nil) != (test.want != "") {
				t.Errorf("%s: it gives %q, %v", test.name, got, err)
			}
		})
	}
}
