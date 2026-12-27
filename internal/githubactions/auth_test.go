package githubactions

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/internal/version"
)

// TestACredentialThatIsNoneIsRefusedAtBuild: the upstream constructor
// refuses it, so a fault of the configuration is named before the first
// request, and does not come back later as the provider's answer to
// nobody. The target is named too: the refusal ends the start of a
// controller that may have several.
func TestACredentialThatIsNoneIsRefusedAtBuild(t *testing.T) {
	key := privateKey(t)
	for name, secret := range map[string]credential.Secret{
		"an empty token":     {},
		"two lines":          {Token: secret.Hide("t0ken\nt0ken")},
		"two words":          {Token: secret.Hide("t0ken t0ken")},
		"no text":            {Token: secret.Hide("t0ken\x7f")},
		"a mark before it":   {Token: secret.Hide("\ufefft0ken")}, // as some editors begin a file
		"no client id":       {App: &credential.AppKey{InstallationID: 42, PrivateKey: key}},
		"no installation id": {App: &credential.AppKey{ClientID: "Iv1.abc", PrivateKey: key}},
		"no private key":     {App: &credential.AppKey{ClientID: "Iv1.abc", InstallationID: 42}},
		"a key that is none": {App: &credential.AppKey{ClientID: "Iv1.abc", InstallationID: 42, PrivateKey: secret.Hide("key")}},
	} {
		_, err := NewClient(ClientConfig{ConfigURL: "https://github.com/acme/app", Credential: secret})
		if err == nil {
			t.Errorf("%s built a client", name)
		} else if !strings.Contains(err.Error(), "invalid credentials") ||
			!strings.Contains(err.Error(), "https://github.com/acme/app") {
			t.Errorf("%s: error = %q; want the credential and the target named", name, err)
		} else if strings.Contains(err.Error(), "t0ken") {
			t.Errorf("%s: %q shows the token", name, err)
		}
		if Check(secret) == nil {
			t.Errorf("%s passes the check", name)
		}
	}
}

// TestAWholeCredentialBuilds, so that the refusals above are about what is
// missing. Whether GitHub takes a token is not checkable offline.
func TestAWholeCredentialBuilds(t *testing.T) {
	for name, secret := range map[string]credential.Secret{
		"a token": {Token: secret.Hide("t0ken")},
		"an app":  {App: &credential.AppKey{ClientID: "Iv1.abc", InstallationID: 42, PrivateKey: privateKey(t)}},
	} {
		if _, err := NewClient(ClientConfig{ConfigURL: "https://github.com/acme/app", Credential: secret}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if err := Check(secret); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// privateKey makes a key as GitHub hands one to an App.
func privateKey(t *testing.T) secret.Text {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return secret.Hide(string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})))
}

// TestGitHubIsToldWhichProgramCalls: what the provider sees of a caller
// is what its support reads, and it is what a release and `runpool
// version` state.
func TestGitHubIsToldWhichProgramCalls(t *testing.T) {
	want := scaleset.SystemInfo{System: "runpool", Version: "v2.0.0", CommitSHA: "6de1afef", Subsystem: "doctor"}
	if got := caller(version.Info{Version: "v2.0.0", Commit: "6de1afef"}, "doctor"); got != want {
		t.Errorf("GitHub is told %+v; want %+v", got, want)
	}

	for name, secret := range map[string]credential.Secret{
		"a token": {Token: secret.Hide("t0ken")},
		"an app":  {App: &credential.AppKey{ClientID: "Iv1.abc", InstallationID: 42, PrivateKey: privateKey(t)}},
	} {
		c, err := NewClient(ClientConfig{ConfigURL: "https://github.com/acme/app", Subsystem: "doctor", Credential: secret})
		if err != nil {
			t.Fatal(err)
		}
		if got, want := c.c.SystemInfo(), caller(version.Read(), "doctor"); got != want {
			t.Errorf("%s: GitHub is told %+v; want %+v", name, got, want)
		}
	}
}
