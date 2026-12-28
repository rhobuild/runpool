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
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/simulated"
)

// writes has GitHub make a set otherwise than it was asked, by the labels and the name of
// the request.
func writes(change func(set map[string]any, labels []string) []string) func(*testing.T) place.Place {
	return changed(func(via http.RoundTripper) by {
		return func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/runnerscalesets") {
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

// makesNone answers a status for each set that has a label with these letters.
func makesNone(with string, status int) func(*testing.T) place.Place {
	return changed(func(via http.RoundTripper) by {
		return func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/runnerscalesets") {
				return via.RoundTrip(r)
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			if strings.Contains(string(body), with) {
				return refusal(r, status), nil
			}
			r = r.Clone(r.Context())
			r.Body = io.NopCloser(bytes.NewReader(body))
			return via.RoundTrip(r)
		}
	})
}

// losesAnAnswer is a GitHub that makes a set, and whose answer is lost once. The client asks
// again by itself, and hears that there is one.
func losesAnAnswer(t *testing.T) place.Place {
	var once sync.Once
	return changed(func(via http.RoundTripper) by {
		return func(r *http.Request) (*http.Response, error) {
			answer, err := via.RoundTrip(r)
			if err == nil && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/runnerscalesets") {
				once.Do(func() { err = errors.Join(errors.New("the connection was cut"), answer.Body.Close()) })
			}
			if err != nil {
				return nil, err
			}
			return answer, nil
		}
	})(t)
}

// takesNoLongOwner refuses a session whose owner has more than 64 characters, which is not
// what the question asks.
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
			if len(session.OwnerName) > 64 {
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
		"it takes them all": {question, 1, measured(as), yes, "20 labels: it was taken, and given back as it was, and 20 of its 20 jobs went to its set"},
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
		"it cuts a name at 64": {question, 1, writes(func(set map[string]any, labels []string) []string {
			name := set["name"].(string)
			set["name"] = name[:min(64, len(name))]
			return labels
		}), no, "a set with a name of 90 characters: it was taken, and given back as another, and 1 of its 1"},
		"it reads arm64 as another word": {question, 1, otherwise(runsOn(func(asks place.RunsOn) place.RunsOn {
			asks.Labels = slices.Clone(asks.Labels)
			if i := slices.Index(asks.Labels, "arm64"); i >= 0 {
				asks.Labels[i] = "aarch64"
			}
			return asks
		})), no, "as arm64: it was taken, and given back as it was, and 1 of its 2"},
		"it refuses an underscore":  {question, 1, makesNone("_a", http.StatusBadRequest), no, "a label with an underscore: GitHub refused it\na label of 64"},
		"it refuses it as a 422":    {question, 1, makesNone("_a", http.StatusUnprocessableEntity), no, "a label with an underscore: GitHub refused it"},
		"it refuses a dot":          {question, 1, makesNone(`.5"`, http.StatusBadRequest), no, "a label with a dot: GitHub refused it"},
		"it refuses capitals":       {question, 1, makesNone("Runpool-A", http.StatusBadRequest), no, "a label with capitals: GitHub refused it"},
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
		"it cuts the name of runner": {question, 1, runner(func(name string) string { return name[:63] }), no, "a runner with a name of 64 characters: it was taken, and given back as another"},
		"it writes that name large":  {question, 1, runner(strings.ToUpper), yes, "a runner with a name of 64 characters: it was taken, and given back as it was"},
		"it lists no such runner":    {question, 1, runner(nil), no, "a runner with a name of 64 characters: it was taken, and GitHub lists none of that name"},
	})
}
