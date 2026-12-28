// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"time"
)

func says(status int, body string, headers ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
}

// refusal is one in the form of the Actions service.
func refusal(status int, exception string) http.HandlerFunc {
	return says(status, `{"message":"words of the day","typeName":"GitHub.Actions.Runtime.WebApi.`+exception+`, GitHub.Actions.Runtime.WebApi"}`)
}

// spent is a limit that has nothing left for an hour, and says so in no Retry-After.
func spent(w http.ResponseWriter, r *http.Request) {
	says(http.StatusForbidden, "", "X-RateLimit-Remaining", "0", "X-RateLimit-Reset", fmt.Sprint(time.Now().Add(time.Hour).Unix()))(w, r)
}

// usual is the answer to a request when all goes well, those of the exchange of the
// credential among them.
func usual(request string) http.HandlerFunc {
	if answer, ok := whenAllGoesWell[request]; ok {
		return answer
	}
	return authenticating(nil).ServeHTTP
}

// inTurn gives each answer once, and the last one from then on.
func inTurn(answers ...http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		answer := answers[0]
		answers = answers[min(1, len(answers)-1):]
		answer(w, r)
	}
}

// counted tells how many requests an answer was given to.
func counted(count *atomic.Int32, answer http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		answer(w, r)
	}
}

// dies ends the connection with no answer, and cut does it half way through one.
func dies(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }

func cut(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		says(status, body, "Content-Length", "1000")(w, r)
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
}

// silent gives no answer, and endless one that does not end. Both last until the
// client leaves, which the server sees once it has read what was asked.
func silent(_ http.ResponseWriter, r *http.Request) {
	if _, err := io.Copy(io.Discard, r.Body); err == nil {
		<-r.Context().Done()
	}
}

func endless(w http.ResponseWriter, r *http.Request) {
	each := time.NewTicker(time.Second)
	defer each.Stop()
	for {
		if _, err := w.Write([]byte(" ")); err != nil {
			return
		}
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			return
		case <-each.C:
		}
	}
}
