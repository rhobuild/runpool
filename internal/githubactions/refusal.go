package githubactions

import (
	"io"
	"net/http"
	"strings"
)

// refusedPageLimit is how many bytes are kept of a refusal that is not
// JSON. The first ones name who answered, which is what a page is worth.
const refusedPageLimit = 512

// shortRefusals cuts the page that comes with a refusal. The upstream
// client quotes the whole body of an answer in its error, which goes to
// the log and to the status report, and a provider or a proxy that is
// failing answers with a page of HTML. JSON passes whole: the client
// reads from it which refusal it is.
type shortRefusals struct{ next http.RoundTripper }

// CloseIdleConnections passes the call on. http.Client looks for a method
// of this name in its transport, and does nothing when there is none.
func (s shortRefusals) CloseIdleConnections() {
	if next, ok := s.next.(interface{ CloseIdleConnections() }); ok {
		next.CloseIdleConnections()
	}
}

func (s shortRefusals) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := s.next.RoundTrip(req)
	if err != nil || resp.StatusCode < http.StatusBadRequest ||
		strings.Contains(resp.Header.Get("Content-Type"), "json") {
		return resp, err
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.LimitReader(resp.Body, refusedPageLimit), resp.Body}
	return resp, nil
}
