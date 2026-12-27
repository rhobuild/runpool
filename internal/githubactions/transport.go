// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/actions/scaleset"
)

// The client reads each answer whole before it looks at it, so these are what an
// answer may take of the memory. A refusal is some words, or a page.
const (
	answerLimit  = 8 << 20
	refusalLimit = 64 << 10
)

// place is what an address is for, where a status alone does not tell one failure
// from another.
type place int

const (
	elsewhere place = iota
	exchange        // of a credential for the token of the service
	groups          // the runner groups of the target
	sets            // the scale sets of a group, or one of them
	opening         // of a session
	session         // one that is open: its renewal and its close
	queue           // of the messages of a session: a poll
)

var (
	scaleSets = regexp.MustCompile(`/_apis/runtime/runnerscalesets(/\d+)?$`)
	sessions  = regexp.MustCompile(`/_apis/runtime/runnerscalesets/\d+/sessions(/[^/]+)?$`)
)

func placeOf(address string) place {
	switch at := sessions.FindStringSubmatch(address); {
	case strings.HasSuffix(address, "/access_tokens"), strings.HasSuffix(address, "/registration-token"),
		strings.HasSuffix(address, "/runner-registration"):
		return exchange
	case strings.Contains(address, "/_apis/runtime/runnergroups"):
		return groups
	case scaleSets.MatchString(address):
		return sets
	case at == nil:
		return elsewhere
	case at[1] == "":
		return opening
	}
	return session
}

// answer is what came of one request.
type answer struct {
	place   place
	status  int // zero when none came
	request string
	pause   time.Duration
	body    bytes.Buffer // of a refusal, of the runner groups, of the scale sets and of a message
	broken  error        // what ended it before its end
	sent    atomic.Bool  // of a poll: the whole request went out
}

func (a *answer) good() bool { return a.status/100 == 2 }

// came reports whether GitHub answered. A refusal says so by its status, whatever
// becomes of its words, and so does an answer that is too long to be read.
func (a *answer) came() bool {
	_, long := errors.AsType[*http.MaxBytesError](a.broken)
	return a.status != 0 && (a.broken == nil || long || !a.good())
}

// announced reports whether a poll brought its number to GitHub: it was answered, or it was
// sent and only our own limit ended it, since GitHub holds one that has nothing to tell.
func (a *answer) announced() bool {
	return a != nil && a.place == queue && (a.good() || a.status == 0 && a.sent.Load() && errors.Is(a.broken, context.DeadlineExceeded))
}

// text is the body with no mark of the order of the bytes, which GitHub may put
// before all.
func (a *answer) text() *bytes.Buffer {
	return bytes.NewBuffer(bytes.TrimPrefix(a.body.Bytes(), []byte("\xef\xbb\xbf")))
}

// read takes from the body the fields that v has. GitHub sends others too.
func (a *answer) read(v any) bool { return json.UnmarshalRead(a.text(), v, asTheClient) == nil }

// refusal gives the name that GitHub gives to it, without its space, and its
// words. A page of another form is its own words.
func (a *answer) refusal() (exception, text string) {
	var said struct {
		TypeName string `json:"typeName"`
		Message  string `json:"message"`
	}
	if a.good() {
		return "", ""
	}
	if !a.read(&said) || cmp.Or(said.TypeName, said.Message) == "" {
		return "", a.body.String()
	}
	name, _, _ := strings.Cut(said.TypeName, ",")
	return name[strings.LastIndex(name, ".")+1:], said.Message
}

// counts reports whether a list says that it has n things. The client takes one that
// does not say how many for a list with nothing in it.
func (a *answer) counts(n int) bool {
	var list struct {
		Count *int `json:"count"`
	}
	return a.read(&list) && list.Count != nil && *list.Count == n
}

// noSet reports whether a scale set that was asked for by its number is not there. A
// 404 of the exchange says that the target is not, and nothing of the set.
func (a *answer) noSet() bool {
	return a != nil && a.place == sets && a.status == http.StatusNotFound
}

// observed is the transport of the client. It bounds each answer and writes what
// came in the call that asked.
type observed struct{ next http.RoundTripper }

// CloseIdleConnections passes the call on. http.Client looks for a method
// of this name in its transport, and does nothing when there is none.
func (o observed) CloseIdleConnections() {
	if next, ok := o.next.(interface{ CloseIdleConnections() }); ok {
		next.CloseIdleConnections()
	}
}

func (o observed) RoundTrip(req *http.Request) (*http.Response, error) {
	a := &answer{place: placeOf(req.URL.Path)}
	if req.Header.Get(scaleset.HeaderScaleSetMaxCapacity) != "" {
		a.place = queue // whose address is any that GitHub gives
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
			// net/http sends it again by itself when the connection that it had kept was dead, and
			// what went out by that one came to nobody.
			GetConn:      func(string) { a.sent.Store(false) },
			WroteRequest: func(wrote httptrace.WroteRequestInfo) { a.sent.Store(wrote.Err == nil) },
		}))
	}
	c, asked := req.Context().Value(callKey{}).(*call)
	if asked {
		c.last, c.spent = a, req.Method == c.how.once && a.place != exchange
	}
	resp, err := o.next.RoundTrip(req)
	if err != nil {
		a.broken = err
		return resp, err
	}
	a.status, a.pause = resp.StatusCode, pauseOf(resp.Header.Get("Retry-After"))
	a.request = words(cmp.Or(resp.Header.Get("X-GitHub-Request-Id"), resp.Header.Get("ActivityId")), "")
	if asked && a.good() && a.place == session && req.Method == http.MethodPatch {
		c.renewed = true
	}
	limit := int64(answerLimit)
	if !a.good() {
		limit = refusalLimit
	}
	resp.Body = &heard{ReadCloser: http.MaxBytesReader(nil, resp.Body, limit), of: a}
	return resp, nil
}

// heard is the body of an answer, of which the call keeps what it needs.
type heard struct {
	io.ReadCloser
	of *answer
}

func (h *heard) Read(p []byte) (int, error) {
	n, err := h.ReadCloser.Read(p)
	if !h.of.good() || h.of.place == groups || h.of.place == sets || h.of.place == queue {
		h.of.body.Write(p[:n])
	}
	if err != nil && !errors.Is(err, io.EOF) {
		h.of.broken = err
	}
	return n, err
}

// pauseOf reads a header Retry-After, which has seconds or an hour.
func pauseOf(asked string) time.Duration {
	if pause, err := time.ParseDuration(asked + "s"); err == nil {
		return max(pause, 0)
	}
	if until, err := http.ParseTime(asked); err == nil {
		return max(time.Until(until), 0)
	}
	return 0
}
