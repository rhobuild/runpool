// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Token is the personal access token that the simulated GitHub knows.
const Token = "simulated-token"

// App is an App of GitHub and one installation of it.
type App struct {
	ClientID     string
	Installation int64
	// Account is where it is installed: an organization, a person or an
	// enterprise, as enterprises/NAME.
	Account string
	Key     *rsa.PublicKey
}

// Install lets an App act, by the private key of the public one given.
func (g *GitHub) Install(app App) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.apps[fmt.Sprint(app.Installation)] = app
}

// purpose is what a secret serves for. One given for another is refused.
type purpose string

const (
	forInstallation purpose = "installation"
	forRegistration purpose = "registration"
	forTenant       purpose = "tenant"
	forQueue        purpose = "queue"
)

// grant is what a secret that was given allows, and until when.
type grant struct {
	purpose purpose
	until   time.Time
	// address is whose secret it is, and session whose queue it opens.
	address string
	session *session
}

// documentedLife is what GitHub's pages give to the token of an installation
// and to the one of a registration.
const documentedLife = time.Hour

// presented is the grant behind the credential of a call, by its scheme.
func (g *GitHub) presented(c *call, scheme string, wanted purpose) (grant, bool) {
	secret, ok := strings.CutPrefix(c.Header.Get("Authorization"), scheme+" ")
	k, known := g.grants[secret]
	return k, ok && known && k.purpose == wanted && time.Now().Before(k.until)
}

// secret makes one for a grant.
func (g *GitHub) secret(k grant) string {
	secret := fmt.Sprintf("%s-%d", k.purpose, g.next())
	g.grants[secret] = k
	return secret
}

func badCredentials() answer { return refuse(http.StatusUnauthorized, "", "Bad credentials") }

// issued is a token in the form that the REST calls of GitHub give it.
func (g *GitHub) issued(k grant) answer {
	return reply(http.StatusCreated, map[string]any{"token": g.secret(k), "expires_at": k.until})
}

func (g *GitHub) installationToken(c *call) answer {
	app, known := g.apps[c.PathValue("installation")]
	bearer, _ := strings.CutPrefix(c.Header.Get("Authorization"), "Bearer ")
	if !known || !app.signed(bearer, time.Now()) {
		return badCredentials()
	}
	return g.issued(grant{purpose: forInstallation, until: time.Now().Add(documentedLife), address: strings.ToLower(app.Account)})
}

// signed reports whether the App wrote the token, with its key, and whether it
// serves now. GitHub admits no token that ends more than ten minutes ahead.
func (a App) signed(token string, now time.Time) bool {
	signed, signature, _ := cutLast(token, ".")
	header, claims, _ := strings.Cut(signed, ".")
	var head struct{ Alg string }
	var body struct {
		Iss      string
		Iat, Exp int64
	}
	mac, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil || !decode(header, &head) || !decode(claims, &body) {
		return false
	}
	digest := sha256.Sum256([]byte(signed))
	return head.Alg == "RS256" && body.Iss == a.ClientID &&
		body.Iat <= now.Unix() && body.Exp > now.Unix() && body.Exp <= now.Add(10*time.Minute).Unix() &&
		rsa.VerifyPKCS1v15(a.Key, crypto.SHA256, digest[:], mac) == nil
}

func cutLast(s, separator string) (before, after string, found bool) {
	at := strings.LastIndex(s, separator)
	if at < 0 {
		return s, "", false
	}
	return s[:at], s[at+len(separator):], true
}

// decode reads one part of a JSON web token.
func decode(part string, v any) bool {
	raw, err := base64.RawURLEncoding.DecodeString(part)
	return err == nil && json.Unmarshal(raw, v) == nil //nolint:forbidigo // a web token may claim what its reader does not know
}

func (g *GitHub) registrationToken(c *call) answer {
	k, installed := g.presented(c, "Bearer", forInstallation)
	if !installed && c.Header.Get("Authorization") != "Bearer "+Token {
		return badCredentials()
	}
	address := c.PathValue("owner")
	if repository := c.PathValue("repository"); repository != "" {
		address += "/" + repository
	}
	if enterprise := c.PathValue("enterprise"); enterprise != "" {
		address = enterprises + enterprise
	}
	address = strings.ToLower(address)
	if installed && address != k.address && !strings.HasPrefix(address, k.address+"/") {
		return refuse(http.StatusForbidden, "", "Resource not accessible by integration")
	}
	return g.issued(grant{purpose: forRegistration, until: time.Now().Add(documentedLife), address: address})
}

// register gives the address and the token of the Actions service. The token
// is a web token, because the client reads from it when it ends.
func (g *GitHub) register(c *call) answer {
	var in struct{ URL string }
	k, ok := g.presented(c, "RemoteAuth", forRegistration)
	if err := c.read(&in); err != nil {
		return refuse(http.StatusBadRequest, "", "%v", err)
	}
	asked, err := url.Parse(in.URL)
	if !ok || err != nil || strings.ToLower(strings.Trim(asked.Path, "/")) != k.address {
		return badCredentials()
	}
	until := time.Now().Add(g.behavior.TenantLife)
	part := base64.RawURLEncoding.EncodeToString
	token := fmt.Sprintf("%s.%s.%s", part([]byte(`{"alg":"RS256","typ":"JWT"}`)),
		part(fmt.Appendf(nil, `{"exp":%d}`, until.Unix())), part(fmt.Append(nil, g.next())))
	g.grants[token] = grant{purpose: forTenant, until: until, address: k.address}
	return reply(http.StatusOK, map[string]any{"url": "https://" + broker + "/rest/", "token": token})
}

// tenant is the address that a call to the Actions service is for.
func (g *GitHub) tenant(c *call) (address string, ok bool) {
	k, ok := g.presented(c, "Bearer", forTenant)
	return k.address, ok
}

// ExpireTenant ends each token of the Actions service that was given. The
// client does not ask for another before the time that the token itself says.
func (g *GitHub) ExpireTenant() {
	g.expire(func(k grant) bool { return k.purpose == forTenant })
}

// ExpireQueueToken ends the tokens that were given for the queue of each set of
// a name.
func (g *GitHub) ExpireQueueToken(set string) {
	g.expire(func(k grant) bool { return k.purpose == forQueue && k.session.set.name == set })
}

func (g *GitHub) expire(which func(grant) bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for secret, k := range g.grants {
		if which(k) {
			k.until = time.Now()
			g.grants[secret] = k
		}
	}
}
