// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// The client below keeps to itself the REST calls that it makes, and the token of an App
// that it makes them with. What Runpool asks of the REST API beside them is asked here: inside
// ask, by the same transport, and with a token of its own.

// renewal is how long before its end the token of an App is left for another one, so that none
// ends on its way.
const renewal = time.Minute

// installation is an App where it is installed, with the token by which it acts there.
type installation struct {
	id     int64
	signer *scaleset.SignerJWTProvider
	// turn is full while one call has what follows. Another one waits for it within its own
	// limit, which a mutex does not know.
	turn  chan struct{}
	token secret.Text
	until time.Time
}

func newInstallation(app *credential.AppKey) (*installation, error) {
	auth := scaleset.GitHubAppAuth{ClientID: app.ClientID, InstallationID: app.InstallationID, PrivateKey: app.PrivateKey.Reveal()}
	if err := auth.Validate(); err != nil {
		return nil, fmt.Errorf("invalid credentials: %w", err)
	}
	key, err := keyIn(auth.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("invalid credentials: %w", err)
	}
	return &installation{id: auth.InstallationID, turn: make(chan struct{}, 1),
		signer: &scaleset.SignerJWTProvider{ClientID: auth.ClientID, Signer: key}}, nil
}

// keyIn reads the private key of an App. GitHub gives it in PKCS #1, and other programs write
// it in PKCS #8.
func keyIn(written string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(written))
	if block == nil {
		return nil, errors.New("the private key is not in PEM")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	if read, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		if key, ok := read.(*rsa.PrivateKey); ok {
			return key, nil
		}
	}
	return nil, errors.New("the private key is none of RSA")
}

// forget leaves a token that GitHub refused, unless another call has the turn: that one may be
// asking for a new one.
func (i *installation) forget() {
	select {
	case i.turn <- struct{}{}:
		i.until = time.Time{}
		<-i.turn
	default:
	}
}

// bearer gives the token of a call. That of an App is asked for by one call, and serves all of
// them until a minute before its end. One that does not say when it ends serves once.
func (c *Client) bearer(ctx context.Context) (secret.Text, error) {
	if c.app == nil {
		return c.token, nil
	}
	select {
	case c.app.turn <- struct{}{}:
		defer func() { <-c.app.turn }()
	case <-ctx.Done():
		return secret.Text{}, ctx.Err()
	}
	if time.Until(c.app.until) > renewal {
		return c.app.token, nil
	}
	signed, err := c.app.signer.Token(ctx)
	if err != nil {
		return secret.Text{}, err
	}
	var given struct {
		Token secret.Text `json:"token"`
		Until time.Time   `json:"expires_at"`
	}
	path := fmt.Sprintf("/app/installations/%d/access_tokens", c.app.id)
	if err := c.send(ctx, http.MethodPost, path, secret.Hide(signed), &given); err != nil {
		return secret.Text{}, err
	}
	if given.Token.IsZero() {
		return secret.Text{}, lacking("token")
	}
	c.app.token, c.app.until = given.Token, given.Until
	return given.Token, nil
}

// get reads what the REST API has at a path. It is for the function that is given to ask.
//
// The token of an App has the permissions that the App had when it was given. So after a refusal
// the next call asks for a new one, and sees what somebody permitted meanwhile.
func (c *Client) get(ctx context.Context, path string, into any) error {
	token, err := c.bearer(ctx)
	if err != nil {
		return err
	}
	err = c.send(ctx, http.MethodGet, path, token, into)
	if status, was := errors.AsType[refused](err); was && status/100 == 4 && c.app != nil {
		c.app.forget()
	}
	return err
}

// refused is the status of an answer that is no success and no limit. What GitHub said with it
// is told by ask.
type refused int

func (refused) Error() string { return "it was refused" }

// send makes a call to the REST API, and again what fails for a moment, as the client below
// does. It is for calls that may be done twice, and lasts as long as the context.
func (c *Client) send(ctx context.Context, method, path string, bearer secret.Text, into any) error {
	api := "https://" + c.at.Host + "/api/v3"
	if address.GitHubRuns(c.at.Host) {
		api = "https://api." + c.at.Host
	}
	request, err := http.NewRequestWithContext(ctx, method, api+path, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+bearer.Reveal())
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", c.agent)
	end, _ := ctx.Deadline()
	for attempt := 0; ; attempt++ {
		answer, body, err := c.once(request) //nolint:bodyclose // once closes it
		if answer != nil && answer.StatusCode/100 == 2 {
			if err != nil {
				return err
			}
			return json.UnmarshalRead(bytes.NewReader(body), into, asTheClient)
		}
		again, _ := scaleset.DefaultShouldRetry(ctx, answer, err) //nolint:errcheck // that is the end of the context, which ask sees
		pause := scaleset.DefaultBackoff(scaleset.DefaultRetryWaitMin, scaleset.DefaultRetryWaitMax, attempt, answer)
		if limit := limitIn(answer, body); limit != nil {
			// Where GitHub names no pause it asks for a minute, which is more than a call has.
			again = again && limit.RetryAfter > 0
			pause, err = max(pause, limit.RetryAfter), limit
		} else if answer != nil {
			err = refused(answer.StatusCode)
		}
		// After a pause that outlasts the call nobody would know why it failed.
		if !again || attempt == scaleset.DefaultRetryMax || pause >= time.Until(end) {
			return err
		}
		select {
		case <-time.After(pause):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// once sends a request and reads the whole answer. A refusal is one by its status, whatever
// becomes of its words.
func (c *Client) once(request *http.Request) (*http.Response, []byte, error) {
	answer, err := c.http.Do(request)
	if err != nil {
		return nil, nil, err
	}
	defer answer.Body.Close()
	body, err := io.ReadAll(answer.Body)
	if answer.StatusCode/100 != 2 {
		err = nil
	}
	return answer, body, err
}

var secondary = regexp.MustCompile(`(?i)\bsecondary rate\b`)

// limitIn tells a limit of GitHub from any other refusal, by the rule of the client below. The
// pause that GitHub asks for is in one of two headers.
func limitIn(answer *http.Response, body []byte) *scaleset.RateLimitError {
	if answer == nil || answer.StatusCode != http.StatusForbidden && answer.StatusCode != http.StatusTooManyRequests {
		return nil
	}
	asked, spent := answer.Header.Get("Retry-After"), answer.Header.Get("X-RateLimit-Remaining") == "0"
	if answer.StatusCode == http.StatusForbidden && asked == "" && !spent && !secondary.Match(body) {
		return nil
	}
	limit := &scaleset.RateLimitError{StatusCode: answer.StatusCode, RetryAfter: pauseOf(asked)}
	if reset, err := strconv.ParseInt(answer.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil && spent && asked == "" {
		limit.RetryAfter = max(time.Until(time.Unix(reset, 0)), 0)
	}
	return limit
}

// path is where the REST API has the address.
func (c *Client) path() string {
	switch c.at.Scope {
	case address.Repository:
		return "/repos/" + c.at.Owner + "/" + c.at.Repository
	case address.Organization:
		return "/orgs/" + c.at.Owner
	case address.Enterprise:
		return "/enterprises/" + c.at.Owner
	}
	return ""
}

// page is a part of a list of the REST API. Each list has things of one kind alone.
type page struct {
	Total        *int             `json:"total_count"`
	Groups       []groupSaid      `json:"runner_groups"`
	Repositories []repositorySaid `json:"repositories"`
	Runners      []runnerSaid     `json:"runners"`
}

// thing is what a list has. One that lacks what it is read for makes the answer unusable.
type thing interface {
	number() int64
	usable() error
}

type groupSaid struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Default    *bool  `json:"default"`
	Public     *bool  `json:"allows_public_repositories"`
	Visibility string `json:"visibility"`
}

func (g groupSaid) number() int64 { return int64(g.ID) }

func (g groupSaid) usable() error {
	if g.ID == 0 || g.Name == "" || g.Default == nil || g.Public == nil || g.Visibility == "" {
		return lacking("id, no name, or does not say whom a group admits")
	}
	return nil
}

type repositorySaid struct {
	ID int64 `json:"id"`
}

func (r repositorySaid) number() int64 { return r.ID }

func (r repositorySaid) usable() error {
	if r.ID == 0 {
		return lacking("id")
	}
	return nil
}

type runnerSaid struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Busy   *bool  `json:"busy"`
}

func (r runnerSaid) number() int64 { return r.ID }

func (r runnerSaid) usable() error {
	if r.ID == 0 || r.Name == "" || r.Status == "" || r.Busy == nil {
		return lacking("id, no name, or does not say how a runner stands")
	}
	return nil
}

const (
	pageSize = 100 // the most that GitHub gives
	// readings is how many times a list is read that changes between two of its pages.
	readings = 3
)

// list gives a list of the address whole, or an error, but for what pages cannot see.
func list[T thing](ctx context.Context, c *Client, op, of string, things func(page) []T) ([]T, error) {
	for range readings {
		all, whole, err := pages(ctx, c, op, of, things)
		if err != nil || whole {
			return all, err
		}
	}
	return nil, &Error{Op: op, Words: "it has not as many as it says, or it changes while it is read", kind: ErrMalformed}
}

// pages reads each page of a list, as a call of its own. When something leaves the list
// meanwhile, what follows it moves to a page that was read, so they are the whole of it only if
// each says that there are as many things as came, and none came twice. Nothing tells of one that
// left while another one came: then the count stays, and one that is there may be missing.
func pages[T thing](ctx context.Context, c *Client, op, of string, things func(page) []T) (all []T, whole bool, err error) {
	seen, total, changed := map[int64]bool{}, 0, false
	for number := 1; ; number++ {
		next, err := ask(ctx, op, repeating, func(ctx context.Context) (page, error) {
			var said page
			if err := c.get(ctx, fmt.Sprintf("%s%s?per_page=%d&page=%d", c.path(), of, pageSize, number), &said); err != nil {
				return page{}, err
			}
			if said.Total == nil {
				return page{}, lacking("count")
			}
			for _, one := range things(said) {
				if err := one.usable(); err != nil {
					return page{}, err
				}
			}
			return said, nil
		})
		if err != nil {
			return nil, false, err
		}
		if number == 1 {
			total = *next.Total
		}
		changed = changed || *next.Total != total
		for _, one := range things(next) {
			changed = changed || seen[one.number()]
			seen[one.number()] = true
			all = append(all, one)
		}
		if changed || len(all) >= total || len(things(next)) == 0 {
			return all, !changed && len(all) == total, nil
		}
	}
}
