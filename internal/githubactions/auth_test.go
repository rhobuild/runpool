// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// installationID is that of the App.
const installationID = 42

var exchangeToken = fmt.Sprintf("POST /api/v3/app/installations/%d/access_tokens", installationID)

// installed is the credential of an App, with a key as GitHub hands one to it.
func installed(t *testing.T) credential.Secret {
	t.Helper()
	return withKey(written("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(newKey(t))))
}

func withKey(key string) credential.Secret {
	return credential.Secret{App: &credential.AppKey{ClientID: "Iv1.abc", InstallationID: installationID, PrivateKey: secret.Hide(key)}}
}

func newKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func written(kind string, form []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: form}))
}

// TestACredentialThatIsNoneIsRefusedAtBuild, so that it does not come back later as an answer of
// GitHub to nobody. The target is named, since a controller may have several, and the credential
// is not shown. The key of an App has two forms.
func TestACredentialThatIsNoneIsRefusedAtBuild(t *testing.T) {
	key := newKey(t)
	form1 := written("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key))
	other, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		used credential.Secret
		good bool
	}{
		"a token":            {credential.Secret{Token: secret.Hide("t0ken")}, true},
		"a key in PKCS #1":   {withKey(form1), true},
		"a key in PKCS #8":   {withKey(written("PRIVATE KEY", other)), true},
		"an empty token":     {credential.Secret{}, false},
		"two lines":          {credential.Secret{Token: secret.Hide("t0ken\nt0ken")}, false},
		"a mark before it":   {credential.Secret{Token: secret.Hide("\ufefft0ken")}, false}, // as some editors begin a file
		"no client id":       {credential.Secret{App: &credential.AppKey{InstallationID: 42, PrivateKey: secret.Hide(form1)}}, false},
		"no installation id": {credential.Secret{App: &credential.AppKey{ClientID: "Iv1.abc", PrivateKey: secret.Hide(form1)}}, false},
		"no key":             {withKey("t0ken"), false},
		"a public key":       {withKey(written("RSA PUBLIC KEY", x509.MarshalPKCS1PublicKey(&key.PublicKey))), false},
	} {
		_, err := NewClient(ClientConfig{ConfigURL: "https://github.com/acme/app", Credential: tc.used})
		if checked := Check(tc.used); (err == nil) != tc.good || (checked == nil) != tc.good {
			t.Errorf("%s: %v, and by its check %v; want it good: %t", name, err, checked, tc.good)
		}
		if err != nil && (!strings.Contains(err.Error(), "https://github.com/acme/app: the credential is refused: invalid credentials") || strings.Contains(err.Error(), "t0ken")) {
			t.Errorf("%s: %q; want the target and the fault named, and nothing of the credential", name, err)
		}
	}
}
