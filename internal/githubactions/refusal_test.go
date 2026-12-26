package githubactions

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestAnOutageIsReportedInALine: the error of a provider that is down goes
// to the log and to the status report of each binding, so it carries the
// status and not the page that came with it.
func TestAnOutageIsReportedInALine(t *testing.T) {
	page := "<title>Unicorn!</title>" + strings.Repeat("<p>We are having a problem.</p>", 1000)
	for name, secret := range map[string]credential.Secret{
		"a token": {Token: secret.Hide("t0ken")},
		"an app":  {App: &credential.AppKey{ClientID: "Iv1.abc", InstallationID: 42, PrivateKey: privateKey(t)}},
	} {
		err := removeRunnerRefusedWith(t, secret, http.StatusServiceUnavailable, "text/html", page)
		if !strings.Contains(err.Error(), "503 Service Unavailable") || !strings.Contains(err.Error(), "Unicorn!") {
			t.Errorf("%s: error = %q; want the status and the start of the page", name, err)
		}
		if len(err.Error()) > 2*refusedPageLimit {
			t.Errorf("%s: the error has %d bytes: it carries the page", name, len(err.Error()))
		}
	}
}

// TestALongRefusalStaysReadable: which refusal it is comes in the JSON of
// the answer, and a cut one would be read as any other failure.
func TestALongRefusalStaysReadable(t *testing.T) {
	err := removeRunnerRefusedWith(t, credential.Secret{Token: secret.Hide("t0ken")}, http.StatusBadRequest, "application/json; charset=utf-8",
		`{"message":"`+strings.Repeat("busy ", refusedPageLimit)+`","typeName":"JobStillRunningException"}`)
	if !errors.Is(err, ErrJobStillRunning) {
		t.Errorf("error = %.200q; want the runner told as busy", err)
	}
}

func removeRunnerRefusedWith(t *testing.T, secret credential.Secret, status int, contentType, body string) error {
	t.Helper()
	server := httptest.NewServer(authenticating(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(ClientConfig{ConfigURL: server.URL + "/acme/app", Credential: secret})
	if err != nil {
		t.Fatal(err)
	}
	err = client.RemoveRunner(t.Context(), 5)
	if err == nil {
		t.Fatal("a refused removal is no error")
	}
	return err
}
