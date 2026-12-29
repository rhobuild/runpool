// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package doctor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/controller/account"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
)

const (
	app, organization = "https://github.com/acme/app", "https://github.com/acme"
	// Two servers, one that gives no answer and one that is in maintenance. Their names are addresses, so nobody looks for them.
	silent, failing = "192.0.2.1", "192.0.2.2"
)

// RoundTrip carries a question to GitHub in the place of the network, as slow as that one is, and gives each
// answer an id.
func (w *world) RoundTrip(r *http.Request) (*http.Response, error) {
	comes := time.After(w.slow)
	if r.URL.Host == silent {
		comes = nil
	}
	select {
	case <-comes:
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
	if r.URL.Host == failing {
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
	}
	answer, err := w.via.RoundTrip(r)
	if err == nil {
		answer.Header.Set("X-GitHub-Request-Id", "ABCD:1234")
	}
	return answer, err
}

// offers has the configuration offer its profiles at some more addresses, by a credential that has this token.
func (w *world) offers(credential, token, group string, urls ...string) {
	w.Helper()
	t := config.Target{RunnerGroup: group, Credential: credential}
	for _, url := range urls {
		at, err := address.Parse(url)
		if err != nil {
			w.Fatal(err)
		}
		t.URLs = append(t.URLs, at)
	}
	for _, p := range w.file.Profiles {
		t.Profiles = append(t.Profiles, p.Name)
	}
	w.file.Targets = append(w.file.Targets, t)
	path := filepath.Join(w.TempDir(), credential)
	if err := os.WriteFile(path, []byte(token), 0o600); err != nil {
		w.Fatal(err)
	}
	w.file.Credentials = append(w.file.Credentials, config.Credential{Name: credential, GitHubTokenFile: path})
}

// TestWhatGitHubAnswersIsJudged for each address by itself, in a time that has an end. What was not reached is
// told as such, and never as what a controller would make.
func TestWhatGitHubAnswersIsJudged(t *testing.T) {
	const opened = "good the address " + app + ": the credential github opens it"
	const needs = "\nThe address has to be there, and the credential needs write permission for "
	const makes = "good runs-on: standard at " + app + ": a controller makes its scale set"
	const goes = "not looked at the scale set gone.x64.ID-1 at " + app + ": the configuration does not ask for it any more. "
	const strangers = ", so anybody could run what he likes on this machine by a pull request\nA controller takes no jobs there. "
	const accepts = ", or accept that with unsafePublicRepositories: true in the entry of that address"
	serving := func(tx *state.Tx, row state.ScaleSet) error { return tx.MarkScaleSetServing(row.ID, int(row.ID)) }
	many := func(server string) (urls []string) {
		for i := range 9 {
			urls = append(urls, fmt.Sprintf("https://%s/acme/app-%d", server, i))
		}
		return urls
	}
	for name, tc := range map[string]struct {
		change func(w *world)
		takes  time.Duration // at most
		says   []string      // of GitHub, all that is said
	}{
		"a new machine": {func(*world) {}, 0, []string{opened, makes}},
		"a credential that is refused": {func(w *world) { w.offers("old", "revoked", "", app+"-old") }, 0, []string{opened,
			"bad the address " + app + "-old: the credential old does not open it: read the number of the address: the credential is refused: 401 Unauthorized: Bad credentials (request ABCD:1234)" + needs + "Administration of that repository", makes}},
		"a credential that only reads": {func(w *world) {
			w.file.Targets = nil
			w.offers("reads", simulator.Token, "Default", organization)
			w.github.Break(simulator.Exchange, simulator.Always(403))
		}, 0, []string{"bad the address " + organization + " in the runner group Default: the credential reads does not open it: " +
			`find scale set "standard": the credential is refused: 403 Forbidden: the test asked for this answer (request ABCD:1234)` + needs + "Self-hosted runners of that organization"}},
		"a runner group that is not there": {func(w *world) { w.offers("other", simulator.Token, "ci", organization) }, 0, []string{opened,
			"bad the address " + organization + ` in the runner group ci: there is no runner group "ci"`, makes}},
		"a repository that is public, and has a set of before": {func(w *world) {
			w.github.Publish("acme/app", true)
			w.had(app, w.github.Number("acme/app"), []string{"standard", "jdk17"}, serving)
		}, 0, []string{opened, "bad the address " + app + ": the repository is public" + strangers + "Make the repository private at GitHub" + accepts,
			"warning the scale set standard.x64.ID-1 at " + app + ": the configuration asks for another one in its place. GitHub does not have this one, so there is nothing to take away"}},
		"a public repository that its entry accepts": {func(w *world) {
			w.github.Publish("acme/app", true)
			w.file.Targets[0].UnsafePublicRepositories = true
		}, 0, []string{opened, makes}},
		"a runner group that lets in public repositories": {func(w *world) {
			w.file.Targets = nil
			large := w.file.Profiles[0]
			large.Name = "large"
			w.file.Profiles = append(w.file.Profiles, large)
			w.github.Group("acme", simulator.RunnerGroup{Name: "ci", Public: true})
			w.offers("other", simulator.Token, "ci", organization)
		}, 0, []string{"good the address " + organization + " in the runner group ci: ", "bad the address " + organization + ` in the runner group ci: the runner group "ci" lets in public repositories` +
			strangers + "Close that runner group to public repositories at GitHub" + accepts}},
		"a server that is silent": {func(w *world) {
			w.offers("ghes", simulator.Token, "", many(silent)...)
			slices.Reverse(w.file.Targets) // so that it is asked first
		}, 31 * time.Second, append(slices.Repeat([]string{"not looked at the address https://" + silent}, 9), opened, makes)},
		"a server that fails": {func(w *world) {
			w.offers("ghes", simulator.Token, "", many(failing)...)
			slices.Reverse(w.file.Targets)
		}, 31 * time.Second, append(slices.Repeat([]string{"not looked at the address https://" + failing}, 9), opened, makes)},
		"a GitHub that is slow": {func(w *world) {
			w.offers("other", simulator.Token, "", app+"-2", app+"-3", app+"-4")
			w.slow = 9 * time.Second // six times for each address
			w.had(app, w.github.Number("acme/app"), []string{"gone"}, serving)
		}, 2 * time.Minute, []string{opened, "good the address " + app + "-2: ", "not looked at the address " + app + "-3: the 2m0s that GitHub has",
			"not looked at the address " + app + "-4: the 2m0s that GitHub has", makes, "good runs-on: standard at " + app + "-2: ",
			goes + "Whether a controller can take this one away is not known: the 2m0s that GitHub has"}},
		"a GitHub that fails later": {func(w *world) {
			w.had(app, w.github.Number("acme/app"), []string{"gone"}, serving)
			w.had(app, w.github.Number("acme/app"), []string{"standard"}, serving)
			finds := 0
			w.github.Break(simulator.Find, simulator.Always(503).Of(func(simulator.Route) bool { finds++; return finds > 1 }))
		}, 30 * time.Second, []string{opened, "not looked at runs-on: standard at " + app + ": whether GitHub still has its scale set standard.x64.ID-2 is not known: read scale set 2: it failed: 503",
			goes + "Whether a controller can take this one away is not known: its server failed at a question before this one"}},
		"a GitHub that asks to wait": {func(w *world) {
			w.file.Targets = nil
			w.offers("other", simulator.Token, "", app, app+"-2")
			w.github.Break(simulator.Address, simulator.Limited(1, time.Hour))
		}, 0, []string{
			"not looked at the address " + app + ": read the number of the address: GitHub asks to wait: 429 Too Many Requests: the test asked for this answer (request ABCD:1234), ask again in 1h0m0s",
			"not looked at the address " + app + "-2: GitHub asked to wait, by this credential"}},
		"a credential whose file is gone": {func(w *world) { w.file.Credentials[0].GitHubTokenFile += "-gone" }, 0,
			[]string{"not looked at the address " + app + ": GitHub was not asked: the credential cannot be used: the credential github: "}},
		"a scale set by a credential whose file is gone": {func(w *world) {
			w.offers("other", "revoked", "", "https://github.com/beta/lib") // which is asked about it too
			w.had(app, w.github.Number("acme/app"), []string{"gone"}, serving)
			w.file.Credentials[0].GitHubTokenFile += "-gone"
		}, 0, []string{"not looked at the address " + app + ": GitHub was not asked: ", "bad the address https://github.com/beta/lib: ",
			goes + "Whether a controller can take this one away is not known: the credential cannot be used: the credential github: "}},
		"an organization that one of its repositories follows": {func(w *world) {
			w.offers("other", simulator.Token, "", "https://github.com/beta/lib")
			w.had(organization, w.github.Number("acme"), []string{"java", "standard"}, serving)
		}, 0, []string{opened, "good the address https://github.com/beta/lib: ", makes, "good runs-on: standard at https://github.com/beta/lib: ",
			"warning the scale set java.x64.ID-1 at " + organization + ": the configuration does not ask for it any more. GitHub does not have this one, so there is nothing to take away\n" +
				"No scale set of this configuration gets a job there with runs-on: java or standard (unless it is of " + app + ")"}},
		"a repository by three names": {func(w *world) {
			w.github.Rename("acme/app", "acme/new")
			w.github.Rename("acme/new", "acme/last")
			w.file.Targets = nil
			w.offers("github", simulator.Token, "", app, organization+"/new")
			w.offers("other", simulator.Token, "", organization+"/last")
		}, 0, []string{opened, "good the address " + organization + "/new: ", "good the address " + organization + "/last: ", makes,
			"good runs-on: standard at " + organization + "/new: one scale set serves it and " + app, "warning runs-on: standard at " + organization + "/last: that address is of the same repository as " + app}},
	} {
		t.Run(name, func(t *testing.T) {
			on(t, enginetest.Machine(), func(w *world) {
				tc.change(w)
				began := time.Now()
				_, all := w.looks(w.Context())
				w.ofGitHub(all, tc.says)
				if took := time.Since(began); took > tc.takes {
					w.Errorf("it took %s", took)
				}
			})
		})
	}
}

// instance is that of the state in the name of a scale set. The tests write ID in its place.
var instance = regexp.MustCompile(`\.[0-9a-f]{8}-`)

// ofGitHub has all that was said of addresses be this, by how each one begins.
func (w *world) ofGitHub(all Report, says []string) {
	w.Helper()
	var found []string
	for _, one := range all {
		if strings.Contains(one.About, "https://") {
			found = append(found, instance.ReplaceAllString(string(one.Verdict)+" "+one.About+": "+one.Message, ".ID-"))
		}
	}
	if !slices.EqualFunc(found, says, strings.HasPrefix) {
		w.Errorf("it says\n%s\ninstead of\n%s", strings.Join(found, "\n"), strings.Join(says, "\n"))
	}
}

// serves is a pool that serves whatever it is given.
type serves struct{}

func (serves) Serve(scalesets.Row) bool { return true }
func (serves) Close(scalesets.Row) bool { return true }

// TestAControllerDoesWithTheSetsWhatDoctorSays, on a machine that has served and got another configuration. That
// of an address which GitHub does not open stays, since nobody knows whether it is still the right one, and so does
// one whose address is of another repository now.
func TestAControllerDoesWithTheSetsWhatDoctorSays(t *testing.T) {
	const old, far = app + "-old", "https://" + failing + "/acme/app"
	const goes = " at " + app + ": the configuration does not ask for it any more. "
	on(t, enginetest.Machine(), func(w *world) {
		own := w.github.Number("acme/app")
		all := []struct {
			labels, url string // the profile first
			number      int64  // of the repository
			says        string // of it
			stays       bool   // at GitHub, after a controller
		}{
			{"standard", app, own, "good runs-on: standard at " + app + ": GitHub has its scale set standard.x64.ID-1", true},
			{"deleted", app, own, "warning runs-on: deleted at " + app + ": GitHub does not have its scale set deleted.x64.ID-2", false},
			{"changed", app, own, "warning runs-on: changed at " + app + ": GitHub does not have its scale set changed.x64.ID-3 any more as it was made. A controller makes another one", false},
			{"refused", app, own, "bad runs-on: refused at " + app + ": GitHub did not make its scale set as a controller last asked: made otherwise than asked\nNo job gets this profile here until it does. A controller asks again by itself", true},
			{"java jdk17", app, own, "warning the scale set java.x64.ID-5 at " + app + ": the configuration asks for another one in its place. A controller makes that one, and takes this one away once it serves\n" +
				"No scale set of this configuration gets a job there with runs-on: jdk17", false},
			{"gone", app, own, "warning the scale set gone.x64.ID-6" + goes + "A controller takes it away\nNo scale set of this configuration gets a job there with runs-on: gone", false},
			{"away", app, own, "warning the scale set away.x64.ID-7" + goes + "GitHub does not have this one, so there is nothing to take away\n", false},
			{"jdk21", app, own, "warning the scale set jdk21.x64.ID-8" + goes + "A controller takes it away\nA job there with runs-on: jdk21 goes to the profile java", false},
			{"wide", app, own, "warning the scale set wide.x64.ID-9" + goes + "A controller takes it away\nA job there with runs-on: wide goes to the profile wide at " + organization + " in the runner group Default, when that group lets it in", false},
			{"standard", app, own + 1000, "warning the scale set standard.x64.ID-10 at " + app + ": that address is of another repository now. No controller can take this one away", true},
			{"standard", old, w.github.Number("acme/app-old"), "not looked at the scale set standard.x64.ID-11 at " + old + ": a controller leaves it as it is until what is told of the address " + old + " is over", true},
			{"standard", far, 7, "warning the scale set standard.x64.ID-12 at " + far + ": the configuration does not ask for it any more. No controller can take this one away, so it stays for as long as that address does: " +
				"the target cannot be reached: the configuration has no credential for its server", false},
		}
		w.file.Profiles = []config.Profile{{Name: "standard"}, {Name: "deleted"}, {Name: "changed"}, {Name: "refused"}, {Name: "java", Labels: []string{"jdk21"}}}
		w.file.Targets, w.files = nil, make([]config.Files, 6)
		w.offers("github", simulator.Token, "", app)
		w.offers("old", "revoked", "", old)
		w.file.Profiles = append(w.file.Profiles, config.Profile{Name: "wide"})
		w.offers("wide", simulator.Token, "Default", organization)
		w.file.Targets[2].Profiles = []string{"wide"}
		accounts := account.New(w.file.Credentials, "controller", w, slog.New(slog.DiscardHandler))
		defer accounts.Close()
		at, err := controller.Targets{Accounts: accounts}.At(w.Context(), "github", app)
		if err != nil {
			w.Fatal(err)
		}
		names, says := make([]string, len(all)), []string{"good the address " + app + ": ", "bad the address " + old + ": ", "good the address " + organization + " in the runner group Default: "}
		for i, one := range all {
			has := strings.Fields(one.labels)
			names[i] = w.had(one.url, one.number, has, func(tx *state.Tx, row state.ScaleSet) error {
				if one.labels == "refused" {
					return tx.FailScaleSet(row.ID, "scale_set_refused", "made otherwise than asked")
				}
				gets := has
				if one.labels == "changed" {
					gets = append(gets, "by-hand") // as somebody gave it at GitHub
				}
				made, err := at.MakeSet(w.Context(), 1, row.Name, gets)
				if err == nil && (one.labels == "deleted" || one.labels == "away" || one.url == far) {
					err = at.DeleteSet(w.Context(), made.GitHubID)
				}
				return errors.Join(err, tx.MarkScaleSetServing(row.ID, made.GitHubID))
			})
			says = append(says, one.says)
		}
		says = slices.Insert(says, 7, "good runs-on: java at "+app+": a controller makes its scale set", "good runs-on: wide at "+organization+" in the runner group Default: a controller makes its scale set")
		_, found := w.looks(w.Context())
		w.ofGitHub(found, says)
		store, err := state.Open(w.Context(), w.dir)
		if err != nil {
			w.Fatal(err)
		}
		defer store.Close()
		serving, ends := context.WithTimeout(w.Context(), 10*time.Minute)
		defer ends()
		there := w.parts.Addresses()
		there.Leave()
		scalesets.New(scalesets.Parts{Entries: there.Entries, Architecture: "x64", GitHub: controller.Targets{Accounts: accounts}.At, Hold: accounts.Hold,
			Book: controller.SetBook{Store: store}, Pool: serves{}, Passed: func(error) {}, Log: w.parts.Log}).Keep(serving)
		for i, one := range all {
			if _, there, err := at.SetNamed(w.Context(), 1, names[i]); err != nil || there != one.stays {
				w.Errorf("after a controller GitHub has the one of %s at %s: %t, %v", one.labels, one.url, there, err)
			}
		}
	})
}

// had writes down a scale set that a controller asked GitHub for at a repository, and gives its name.
func (w *world) had(url string, number int64, labels []string, then func(tx *state.Tx, row state.ScaleSet) error) (name string) {
	w.Helper()
	at, err := address.Parse(url)
	if err != nil {
		w.Fatal(err)
	}
	w.wrote(false, func(tx *state.Tx) error {
		row, err := tx.EnsureScaleSet(state.NewScaleSet{Target: state.Target{Server: at.Host, Scope: at.Scope, GitHubID: number, URL: at.URL},
			RunnerGroup: state.RunnerGroup{GitHubID: 1}, Profile: labels[0], Architecture: "x64", Labels: labels})
		if err != nil {
			return err
		}
		name = row.Name
		return then(tx, row)
	})
	return name
}
