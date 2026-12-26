// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package job

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/witness"
)

// TestMain lets the program of the tests be the one that a bench runs.
func TestMain(m *testing.M) {
	if os.Getenv("JOB_TEST_PROGRAM") != "" {
		text, err := io.ReadAll(os.Stdin)
		if err != nil {
			os.Exit(1)
		}
		fmt.Printf("%s\n", text)
		fmt.Fprintln(os.Stderr, "wrong")
		os.Exit(5)
	}
	os.Exit(m.Run())
}

func TestThePlanTravelsAsOneWord(t *testing.T) {
	plan := Plan{Do: Steps, Exit: 23, Closed: "10.1.0.1:22", Tries: witness.Plan([]netip.Addr{netip.MustParseAddr("10.1.0.1")}, 7)}
	word, err := plan.Credential()
	if err != nil || strings.ContainsAny(word, " \n") {
		t.Fatalf("%q, %v", word, err)
	}
	if got, err := ReadCredential(word); err != nil || !reflect.DeepEqual(got, plan) {
		t.Errorf("%+v, %v", got, err)
	}
	for _, wrong := range []string{"", "not a word!", "e30K e30K", "eyJtb3JlIjoxfQ=="} {
		if plan, err := ReadCredential(wrong); err == nil {
			t.Errorf("%q was taken for %+v", wrong, plan)
		}
	}
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTheCredentialIsLookedForInEveryCommandLine(t *testing.T) {
	proc := t.TempDir()
	if _, err := hidden(proc, "secret"); !errors.Is(err, result.ErrNoControl) {
		t.Errorf("with no process: %v", err)
	}
	put(t, proc+"/1/cmdline", "/runpool/helper\x00capsule\x00")
	put(t, proc+"/self/cmdline", "secret")
	if seen, err := hidden(proc, "secret"); err != nil {
		t.Errorf("%q, %v", seen, err)
	}
	put(t, proc+"/27/cmdline", "/run.sh\x00--jitconfig\x00secret\x00")
	if _, err := hidden(proc, "secret"); err == nil || errors.Is(err, result.ErrNoControl) {
		t.Errorf("it is in a command line: %v", err)
	}
}

func newTestBench(t *testing.T) *bench {
	t.Helper()
	return &bench{folder: t.TempDir(), log: io.Discard, text: "the text of this job"}
}

func TestAnotherJobReadsWhatWasKept(t *testing.T) {
	folder := t.TempDir()
	mounts := filepath.Join(t.TempDir(), "mountinfo")
	b := newTestBench(t)
	if _, err := kept(folder); err == nil {
		t.Error("nobody left anything, and it was read")
	}
	put(t, mounts, "700 690 8:1 / / rw - overlay overlay rw\n")
	if _, err := b.cache(folder, mounts); err == nil {
		t.Error("a folder of the container was taken for a volume")
	}
	put(t, mounts, "700 690 8:1 / / rw - overlay overlay rw\n701 700 8:1 /volumes/lane/_data "+folder+" rw - ext4 /dev/root rw\n")
	if _, err := b.cache(folder, mounts); err != nil {
		t.Fatal(err)
	}
	if seen, err := kept(folder); err != nil || !strings.Contains(seen, b.text) {
		t.Errorf("%q, %v", seen, err)
	}
}

func TestOnlyTheGatewaysAnswerIsARefusal(t *testing.T) {
	for _, test := range []struct {
		name    string
		err     error
		refused bool
	}{
		{"nobody is there", &net.OpError{Err: os.NewSyscallError("connect", syscall.EHOSTUNREACH)}, true},
		{"the address itself refuses", &net.OpError{Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, false},
		{"a silence", &net.OpError{Err: os.ErrDeadlineExceeded}, false},
		{"there is no route", &net.OpError{Err: os.NewSyscallError("connect", syscall.ENETUNREACH)}, false},
	} {
		if _, err := judgeRefusal("10.1.0.1:22", time.Millisecond, test.err); (err == nil) != test.refused {
			t.Errorf("%s: %v", test.name, err)
		}
	}
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	if seen, err := refused(t.Context(), server.Listener.Addr().String()); err == nil {
		t.Errorf("it was reached, and says %q", seen)
	}
}

// wire answers a request with no network.
type wire func(*http.Request) (*http.Response, error)

func (w wire) RoundTrip(r *http.Request) (*http.Response, error) { return w(r) }

// TestOnlyAServerThatIsBusyIsAskedAgain: a second try of anything else would hide that
// the way out of a job fails now and then.
func TestOnlyAServerThatIsBusyIsAskedAgain(t *testing.T) {
	sum := sha256.Sum256([]byte("a file"))
	for name, test := range map[string]struct {
		codes []int // 0 is a way that breaks
		tries int
		taken bool
	}{
		"busy twice":     {[]int{500, 429, 200}, 3, true},
		"busy all along": {[]int{503, 503, 503, 200}, 3, false},
		"not there":      {[]int{404, 200}, 1, false},
		"a broken way":   {[]int{0, 200}, 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tries, log := 0, bytes.Buffer{}
				client := &http.Client{Transport: wire(func(*http.Request) (*http.Response, error) {
					code := test.codes[tries]
					tries++
					if code == 0 {
						return nil, io.ErrUnexpectedEOF
					}
					return &http.Response{StatusCode: code, Status: http.StatusText(code), Body: io.NopCloser(strings.NewReader("a file"))}, nil
				})}
				_, err := Fetch(t.Context(), client, &log, "http://example.test/", hex.EncodeToString(sum[:]))
				if told := strings.Count(log.String(), "\n"); (err == nil) != test.taken || tries != test.tries || told != tries-1 {
					t.Errorf("%d tries, %d told, %v", tries, told, err)
				}
			})
		})
	}
}

func TestAFileIsTakenByItsChecksum(t *testing.T) {
	sum := sha256.Sum256([]byte("a file"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sent-on":
			http.Redirect(w, r, "/file", http.StatusFound)
		case "/file":
			if _, err := io.WriteString(w, "a file"); err != nil {
				t.Error(err)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	for _, test := range []struct {
		name, path, sum string
		taken           bool
	}{
		{"the right one", "/file", hex.EncodeToString(sum[:]), true},
		{"sent to another address", "/sent-on", hex.EncodeToString(sum[:]), true},
		{"another one", "/file", strings.Repeat("0", 64), false},
		{"none", "/none", hex.EncodeToString(sum[:]), false},
	} {
		if size, err := Fetch(t.Context(), http.DefaultClient, io.Discard, server.URL+test.path, test.sum); (err == nil) != test.taken || test.taken && size != 6 {
			t.Errorf("%s: %d bytes, %v", test.name, size, err)
		}
	}
}

func TestAProgramIsToldApartFromItsFailure(t *testing.T) {
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("JOB_TEST_PROGRAM", "1")
	var log bytes.Buffer
	b := newTestBench(t)
	b.log = &log
	got, err := b.run(t.Context(), "a line", program, "an argument")
	if want := (ran{out: "a line", wrong: "wrong", code: 5}); err != nil || got != want {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := b.must(t.Context(), program, "an argument"); err == nil || !strings.Contains(err.Error(), "wrong") {
		t.Errorf("it ended with 5, and the error is %v", err)
	}
	if _, err := b.run(t.Context(), "", filepath.Join(b.folder, "none")); err == nil {
		t.Error("a program that is not there ran")
	}
}

func TestTheWriterIsTheFirstThatDockerFinds(t *testing.T) {
	folders := func(all ...string) func(string) bool {
		return func(folder string) bool { return strings.Contains(strings.Join(all, " "), folder) }
	}
	const path = "/runpool/bin:/usr/local/sbin:/usr/sbin"
	for _, test := range []struct {
		name, static string
		has          func(string) bool
		want         string
	}{
		{"ours comes first", "/runpool/bin", folders("/runpool/bin", "/usr/sbin"), Static},
		{"ours lies aside", "/runpool/aside", folders("/runpool/aside", "/usr/sbin"), Distro},
		{"there is none", "/runpool/aside", folders("/runpool/aside"), ""},
	} {
		if got, err := firstWriter(path, test.static, test.has); got != test.want || (err == nil) != (test.want != "") {
			t.Errorf("%s: %q, %v", test.name, got, err)
		}
	}
}

func TestOursIsFoundInEitherPlace(t *testing.T) {
	root := t.TempDir()
	places := []string{filepath.Join(root, "bin"), filepath.Join(root, "aside")}
	if got, err := staticFolder(places); err == nil {
		t.Errorf("%q holds nothing", got)
	}
	put(t, places[1]+"/iptables", "")
	if got, err := staticFolder(places); got != places[1] || err != nil {
		t.Errorf("%q, %v", got, err)
	}
}
