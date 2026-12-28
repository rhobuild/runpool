// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/simulated"
)

// Where a set is made, and a runner is registered.
const (
	theSets    = "/runnerscalesets"
	theRunners = "/generatejitconfig"
)

// writes has GitHub make a set otherwise than it was asked, by the labels and the name of
// the request.
func writes(change func(set map[string]any, labels []string) []string) func(*testing.T) place.Place {
	return changed(func(via http.RoundTripper) by {
		return func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, theSets) {
				return via.RoundTrip(r)
			}
			var set map[string]any
			if err := errors.Join(json.NewDecoder(r.Body).Decode(&set), r.Body.Close()); err != nil {
				return nil, err
			}
			var labels []string
			for _, one := range set["labels"].([]any) {
				labels = append(labels, one.(map[string]any)["name"].(string))
			}
			var all []map[string]string
			for _, label := range change(set, labels) {
				all = append(all, map[string]string{"name": label})
			}
			set["labels"] = all
			body, err := json.Marshal(set)
			if err != nil {
				return nil, err
			}
			r = r.Clone(r.Context())
			r.Body, r.ContentLength, r.GetBody = io.NopCloser(bytes.NewReader(body)), int64(len(body)), nil
			return via.RoundTrip(r)
		}
	})
}

// makes answers a status in place of making a set or a runner, by its name and by the whole
// of the request, or makes it when that is 0.
func makes(what string, status func(name, body string) int) func(*testing.T) place.Place {
	return changed(func(via http.RoundTripper) by {
		return func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, what) {
				return via.RoundTrip(r)
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			var asked struct{ Name string }
			if err := json.Unmarshal(body, &asked); err != nil {
				return nil, err
			}
			if status := status(asked.Name, string(body)); status != 0 {
				return refusal(r, status), nil
			}
			r = r.Clone(r.Context())
			r.Body = io.NopCloser(bytes.NewReader(body))
			return via.RoundTrip(r)
		}
	})
}

// makesNone answers a status for each set that has a label with these letters.
func makesNone(with string, status int) func(*testing.T) place.Place {
	return makes(theSets, func(_, body string) int {
		if strings.Contains(body, with) {
			return status
		}
		return 0
	})
}

// takesNames refuses each set whose name has more characters.
func takesNames(most int) func(*testing.T) place.Place {
	return makes(theSets, func(name, _ string) int {
		if len(name) > most {
			return http.StatusBadRequest
		}
		return 0
	})
}

// takesNoName refuses each set, or each runner, whose name matches.
func takesNoName(what, matches string) func(*testing.T) place.Place {
	names := regexp.MustCompile(matches)
	return makes(what, func(name, _ string) int {
		if names.MatchString(name) {
			return http.StatusBadRequest
		}
		return 0
	})
}

// takesNoDot refuses the name of 64 characters, and gives a status for each other one with a
// dot. No set has one but those that are named as Runpool names them.
func takesNoDot(status int) func(*testing.T) place.Place {
	return makes(theSets, func(name, _ string) int {
		switch {
		case !strings.Contains(name, "."):
			return 0
		case len(name) == 64:
			return http.StatusBadRequest
		}
		return status
	})
}

// losesAnAnswer is a GitHub that makes a set, and whose answer is lost once. The client asks
// again by itself, and hears that there is one.
func losesAnAnswer(t *testing.T) place.Place {
	var once sync.Once
	return changed(func(via http.RoundTripper) by {
		return func(r *http.Request) (*http.Response, error) {
			answer, err := via.RoundTrip(r)
			if err == nil && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, theSets) {
				once.Do(func() { err = errors.Join(errors.New("the connection was cut"), answer.Body.Close()) })
			}
			if err != nil {
				return nil, err
			}
			return answer, nil
		}
	})(t)
}

// takesNoLongOwner refuses a session whose owner is as long as the longest name of a set,
// which is not what the question asks.
func takesNoLongOwner(t *testing.T) place.Place {
	return changed(func(via http.RoundTripper) by {
		return func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/sessions") {
				return via.RoundTrip(r)
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			var session struct{ OwnerName string }
			if err := json.Unmarshal(body, &session); err != nil {
				return nil, err
			}
			if len(session.OwnerName) >= 64 {
				return refusal(r, http.StatusBadRequest), nil
			}
			r = r.Clone(r.Context())
			r.Body = io.NopCloser(bytes.NewReader(body))
			return via.RoundTrip(r)
		}
	})(t)
}

func refusal(r *http.Request, status int) *http.Response {
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: http.Header{},
		Body: io.NopCloser(strings.NewReader(`{"message":"no"}`)), Request: r}
}

// named is a GitHub that gives another name to a runner, or lists none.
type named struct {
	*simulated.Place
	as func(string) string
}

func (n named) Runner(ctx context.Context, at place.Address, set int, name string) (*scaleset.RunnerReference, error) {
	made, err := n.Place.Runner(ctx, at, set, name)
	if err != nil || n.as == nil {
		return nil, err
	}
	made.Name = n.as(made.Name)
	return made, nil
}

func TestEachFormIsAsked(t *testing.T) {
	const question = "forms-of-a-label"
	runner := func(as func(string) string) func(*testing.T) place.Place {
		return func(t *testing.T) place.Place { return named{simulated.New(t, simulator.Measured()), as} }
	}
	answers(t, map[string]asked{
		"it has the sets of a round before": {question, 2, measured(as), yes, ""},
		"it takes them all": {question, 1, measured(as), yes, "20 labels: it was taken, and given back as it was, and 20 of its 20 jobs went to its set\n" +
			"a set with a name of 64 characters: it was taken, and given back as it was, and 1 of its 1 jobs went to its set\n" +
			"a runner with a name of 54 characters: it was taken, and given back as it was"},
		"it writes them small": {question, 1, writes(func(set map[string]any, labels []string) []string {
			set["name"] = strings.ToLower(set["name"].(string))
			for i := range labels {
				labels[i] = strings.ToLower(labels[i])
			}
			return labels
		}), yes, "ARM64, asked for as ARM64 and as arm64: it was taken, and given back as it was, and 2 of its 2"},
		"it cuts a label at 63": {question, 1, writes(func(_ map[string]any, labels []string) []string {
			for i := range labels {
				labels[i] = labels[i][:min(63, len(labels[i]))]
			}
			return labels
		}), no, "a label of 64 characters: it was taken, and given back as another, and 0 of its 1"},
		"it keeps 19 labels": {question, 1, writes(func(_ map[string]any, labels []string) []string {
			return labels[:min(19, len(labels))]
		}), no, "20 labels: it was taken, and given back as another, and 19 of its 20"},
		"it cuts a name at 63": {question, 1, writes(func(set map[string]any, labels []string) []string {
			name := set["name"].(string)
			set["name"] = name[:min(63, len(name))]
			return labels
		}), no, "a set with a name of 64 characters: it was taken, and given back as another, and 1 of its 1"},
		"it reads arm64 as another word": {question, 1, otherwise(runsOn(func(asks place.RunsOn) place.RunsOn {
			asks.Labels = slices.Clone(asks.Labels)
			if i := slices.Index(asks.Labels, "arm64"); i >= 0 {
				asks.Labels[i] = "aarch64"
			}
			return asks
		})), no, "as arm64: it was taken, and given back as it was, and 1 of its 2"},
		"it takes names of 63": {question, 1, takesNames(63), no,
			"a set with a name of 64 characters: GitHub refused it, and the longest that it takes has 63\na runner"},
		"it takes names of 34":      {question, 1, takesNames(34), no, "GitHub refused it, and the longest that it takes has 34\na runner"},
		"it takes no dot in a name": {question, 1, takesNoDot(http.StatusBadRequest), no, "GitHub refused it, and one of 28 too\na runner"},
		"it refuses an underscore":  {question, 1, makesNone("_a", http.StatusBadRequest), no, "a label with an underscore: GitHub refused it\na label of 64"},
		"it refuses it as a 422":    {question, 1, makesNone("_a", http.StatusUnprocessableEntity), no, "a label with an underscore: GitHub refused it"},
		"it refuses a dot":          {question, 1, makesNone(`.5"`, http.StatusBadRequest), no, "a label with a dot: GitHub refused it"},
		"it refuses capitals":       {question, 1, makesNone("Runpool-A", http.StatusBadRequest), no, "a label with capitals: GitHub refused it"},
		"it refuses a digit first":  {question, 1, makesNone(`"5runpool`, http.StatusBadRequest), no, "a label with a digit first and a hyphen last: GitHub refused it"},
		"it refuses a hyphen last":  {question, 1, makesNone(`-"`, http.StatusBadRequest), no, "a label with a digit first and a hyphen last: GitHub refused it"},
		"it refuses self-hosted":    {question, 1, makesNone("self-hosted", http.StatusBadRequest), no, "self-hosted: GitHub refused it"},
		"it refuses them all":       {question, 1, makesNone("name", http.StatusBadRequest), none, "refused every form"},
		"it fails":                  {question, 1, makesNone("_a", http.StatusNotImplemented), none, "a label with an underscore"},
		"it does not know who asks": {question, 1, makesNone("_a", http.StatusUnauthorized), none, "a label with an underscore"},
		"it forbids the call":       {question, 1, makesNone("_a", http.StatusForbidden), none, "a label with an underscore"},
		"it does not find itself":   {question, 1, makesNone("_a", http.StatusNotFound), none, "a label with an underscore"},
		"it is in a conflict":       {question, 1, makesNone("_a", http.StatusConflict), none, "a label with an underscore"},
		"it refuses one, and then the polls": {question, 1, func(t *testing.T) place.Place {
			at := makesNone("_a", http.StatusBadRequest)(t).(*simulated.Place)
			at.GitHub.Break(simulator.Poll, simulator.Always(http.StatusNotImplemented))
			return at
		}, no, "a label with an underscore: GitHub refused it"},
		"an answer of it is lost":    {question, 1, losesAnAnswer, yes, "1 of 2 rounds gave nothing to judge"},
		"it takes no long owner":     {question, 1, takesNoLongOwner, yes, ""},
		"it gives a job twice":       {question, 1, otherwise(twice), no, "a label with a dot: it was taken, and given back as it was, and 0 of its 1 jobs"},
		"a job goes to another set":  {question, 1, otherwise(allGoToTheFirst), no, "a label with a dot: it was taken, and given back as it was, and 0 of its 1 jobs"},
		"it cuts the name of runner": {question, 1, runner(func(name string) string { return name[:53] }), no, "a runner with a name of 54 characters: it was taken, and given back as another"},
		"it writes that name large":  {question, 1, runner(strings.ToUpper), yes, "a runner with a name of 54 characters: it was taken, and given back as it was"},
		"it lists no such runner":    {question, 1, runner(nil), no, "a runner with a name of 54 characters: it was taken, and GitHub lists none of that name"},
	})
}

// TestEachCharacterOfANameIsAsked: a profile may have each of these, and then the name of its
// set and that of its runner have it too.
func TestEachCharacterOfANameIsAsked(t *testing.T) {
	all := map[string]asked{}
	for character, matches := range map[string]string{"a digit first": "^[0-9]", "a capital": "[A-Z]", "an underscore": "_", "a dot": `\.`} {
		all["a set with "+character] = asked{"forms-of-a-label", 1, takesNoName(theSets, matches), no,
			"a set with a name of 64 characters: GitHub refused it, and one of 28 too\na runner"}
		all["a runner with "+character] = asked{"forms-of-a-label", 1, takesNoName(theRunners, matches), no,
			"a runner with a name of 54 characters: GitHub refused it"}
	}
	answers(t, all)
}

// TestWhatGitHubSaysOfARefusalStays, beside the answer: it may be the limit itself.
func TestWhatGitHubSaysOfARefusalStays(t *testing.T) {
	for of, at := range map[string]func(*testing.T) place.Place{
		"a label with an underscore": makesNone("_a", http.StatusBadRequest),
		"a runner with a name of 54 characters": func(t *testing.T) place.Place {
			at := simulated.New(t, simulator.Measured())
			at.GitHub.Break(simulator.JIT, simulator.Always(http.StatusBadRequest))
			return at
		},
	} {
		t.Run(of, func(t *testing.T) {
			answer, err := ask(t, "forms-of-a-label", 1, at)
			if err != nil || answer.Holds || len(answer.Amiss) != 1 || !errors.Is(answer.Amiss[0], place.ErrRefused) ||
				!strings.HasPrefix(answer.Amiss[0].Error(), of+": ") {
				t.Errorf("it gave %+v and %v; want a no, with the refusal of %s beside it", answer, err, of)
			}
		})
	}
}

// TestALookThatIsCutShortSaysNothingOfTheLength, and tells why it ended.
func TestALookThatIsCutShortSaysNothingOfTheLength(t *testing.T) {
	answer, err := ask(t, "forms-of-a-label", 1, takesNoDot(http.StatusNotImplemented))
	saw := []string{"a set with a name of 64 characters: GitHub refused it"}
	if err != nil || answer.Holds || !slices.Equal(answer.Saw, saw) || len(answer.Amiss) != 2 || errors.Is(answer.Amiss[1], place.ErrRefused) {
		t.Errorf("it gave %+v and %v; want a no with %q, and why the look ended", answer, err, saw)
	}
}
