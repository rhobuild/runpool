// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package iptables

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"testing"
)

// answers is a network in which each address has one answer.
type answers map[string][]byte

func (a answers) RoundTrip(request *http.Request) (*http.Response, error) {
	body, ok := a[request.URL.String()]
	if !ok {
		return nil, errors.New("nobody is there")
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), Request: request}, nil
}

func TestOnlyTheRightBytesAreKept(t *testing.T) {
	right, wrong := []byte("the archive"), []byte("another archive")
	sum := sha256.Sum256(right)
	source := Source{Name: "part", Version: "1.0", URL: "https://author.example/part-1.0.tar.gz", SHA256: hex.EncodeToString(sum[:])}
	second := mirror + "part-1.0.tar.gz"
	for _, test := range []struct {
		name string
		net  answers
		kept bool
	}{
		{"the author answers", answers{source.URL: right}, true},
		{"the author does not answer", answers{second: right}, true},
		{"the author has other bytes", answers{source.URL: wrong, second: right}, true},
		{"both have other bytes", answers{source.URL: wrong, second: wrong}, false},
		{"nobody answers", answers{}, false},
		{"an answer with no end", answers{source.URL: make([]byte, maxArchive+1)}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			folder := t.TempDir()
			path, err := Fetch(t.Context(), &http.Client{Transport: test.net}, source, folder)
			if (err == nil) != test.kept {
				t.Fatalf("the error is %v", err)
			}
			if test.kept {
				if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, right) {
					t.Errorf("%q was kept, %v", got, err)
				}
				return
			}
			if left, err := os.ReadDir(folder); err != nil || len(left) > 0 {
				t.Errorf("%v is there, %v", left, err)
			}
		})
	}
}
