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
	"testing"
	"testing/synctest"
	"time"
)

// answers is a network in which each address has one answer, once the first
// questions of late were lost.
type answers struct {
	bodies map[string][]byte
	late   int
}

func (a *answers) RoundTrip(request *http.Request) (*http.Response, error) {
	if a.late > 0 {
		a.late--
		return nil, errors.New("nobody is there yet")
	}
	body, ok := a.bodies[request.URL.String()]
	if !ok {
		return &http.Response{StatusCode: http.StatusNotFound, Status: "404 Not Found", Body: http.NoBody, Request: request}, nil
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), Request: request}, nil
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
	right, wrong := []byte("the archive"), []byte("another archive")
	source := made("part", string(right))
	first, second := source.URL, mirror+"part-1.0.tar.gz"
	for _, test := range []struct {
		name string
		net  answers
		kept bool
	}{
		{"the author answers", answers{bodies: map[string][]byte{first: right}}, true},
		{"the author does not answer", answers{bodies: map[string][]byte{second: right}}, true},
		{"the author has other bytes", answers{bodies: map[string][]byte{first: wrong, second: right}}, true},
		{"both answer the second time", answers{bodies: map[string][]byte{first: right, second: right}, late: 2}, true},
		{"both have other bytes", answers{bodies: map[string][]byte{first: wrong, second: wrong}}, false},
		{"nobody has it", answers{}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				got, err := fetch(t.Context(), &http.Client{Transport: &test.net}, source)
				if (err == nil) != test.kept {
					t.Fatalf("the error is %v", err)
				}
				if test.kept != bytes.Equal(got, right) || (!test.kept && got != nil) {
					t.Errorf("%d bytes were given", len(got))
				}
			})
		})
	}
}

// silent is a network in which the author takes the question and never answers.
type silent struct{ mirror answers }

func (s *silent) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Host != "author.example" {
		return s.mirror.RoundTrip(request)
	}
	<-request.Context().Done()
	return nil, request.Context().Err()
}

// TestAnAuthorThatHangsLeavesTimeToTheMirror: the job that compiles has eleven
// minutes, and asks four authors twice.
func TestAnAuthorThatHangsLeavesTimeToTheMirror(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := made("part", "the archive")
		net := &silent{answers{bodies: map[string][]byte{mirror + source.Archive(): []byte("the archive")}}}
		start := time.Now()
		if _, err := fetch(t.Context(), &http.Client{Transport: net}, source); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(start); took != time.Minute {
			t.Errorf("the mirror was asked after %s", took)
		}
	})
}

// endless answers with more than any archive has, and counts what is taken.
type endless struct{ taken int }

func (e *endless) RoundTrip(request *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(e), Request: request}, nil
}

func (e *endless) Read(into []byte) (int, error) {
	if e.taken > 2*maxArchive {
		return 0, io.EOF // so that a reader with no limit ends too
	}
	e.taken += len(into)
	return len(into), nil
}

func TestAnAnswerWithNoEndIsLeft(t *testing.T) {
	var net endless
	_, err := download(t.Context(), &http.Client{Transport: &net}, "https://author.example/")
	if err == nil || net.taken != maxArchive+1 {
		t.Errorf("%d bytes were taken, and the error is %v", net.taken, err)
	}
}
