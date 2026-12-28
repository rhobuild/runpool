// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// TestNoJobGetsAPrivateKey, in no form that says that it is one. None of these is one.
func TestNoJobGetsAPrivateKey(t *testing.T) {
	const (
		pem         = "-----BEGIN RSA PRIVATE KEY-----\nbm90IGE=\n-----END RSA PRIVATE KEY-----\n"
		certificate = "-----BEGIN CERTIFICATE-----\nbm90IG9uZQ==\n-----END CERTIFICATE-----\n"
		public      = `{"kty": "OKP", "crv": "Ed25519", "x": "bm90IG9uZQ"}`
		web         = `{"kty": "OKP", "crv": "Ed25519", "x": "bm90IG9uZQ", "d": "bm90IG9uZQ"}`
	)
	in64 := func(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }
	inJSON := func(text string) string { return `{"key": "` + strings.ReplaceAll(text, `"`, `\"`) + `"}` }
	inUTF16 := func(text string) string { return "\xff\xfe" + strings.Join(strings.Split(text, ""), "\x00") + "\x00" }
	client := "client-certificate-data: " + in64(certificate) + "\nclient-key-data: " + in64(pem) + "\n"
	keys := map[string]string{
		"PEM after a certificate, in a line": `{"certificate": "` + strings.ReplaceAll(certificate+pem, "\n", `\n`) + `"}`,
		"PEM of any type":                    "-----BEGIN PRIVATE KEY-----\n",
		"PEM of a type with a hyphen":        "-----BEGIN A-B PRIVATE KEY-----\n",
		"PEM in UTF-16":                      inUTF16(pem),
		"PEM in base64, twice":               "config: " + in64(client) + "\n",
		"PEM in the base64 of an address":    base64.URLEncoding.EncodeToString([]byte("-----BEGIN ?AB~ PRIVATE KEY-----\n")),
		"OpenPGP":                            "-----BEGIN PGP PRIVATE KEY BLOCK-----\n",
		"SSH":                                "---- BEGIN SSH2 ENCRYPTED PRIVATE KEY ----\n",
		"PuTTY":                              "PuTTY-User-Key-File-3: ssh-ed25519\n",
		"age":                                "# a comment\nAGE-SECRET-KEY-1NOTONE\n",
		"minisign":                           "untrusted comment: minisign encrypted secret key\nbm90IG9uZQ==\n",
		"WireGuard":                          "[Interface]\nPrivateKey = " + in64(strings.Repeat("a", 32)) + "\n",
		"a JSON Web Key":                     web,
		"a JSON Web Key in a text":           inJSON(web),
	}
	// What stands before a key moves its letters in base64, and so do the ends of the lines, which are
	// short here, so that some stand in the words that are looked for.
	for before := range 4 {
		bundle := in64(certificate + strings.Repeat("a", before) + pem)
		for how, end := range map[string]string{"in one line": "", "by lines": "\r\n    ", "by lines of JSON": `\r\n`} {
			lines := slices.Collect(slices.Chunk([]byte(bundle), 10))
			keys[fmt.Sprintf("PEM in base64 after %d letters, %s", before, how)] = string(bytes.Join(lines, []byte(end)))
		}
	}
	for name, text := range keys {
		if !hasPrivateKey([]byte(text)) {
			t.Errorf("%s is taken for a job", name)
		}
	}
	for name, text := range map[string]string{
		"nothing":                    "",
		"a certificate in base64":    "certificate-authority-data: " + in64(certificate) + "\n",
		"a public key":               "-----BEGIN PUBLIC KEY-----\nbm90IG9uZQ==\n-----END PUBLIC KEY-----\n",
		"the words alone":            "a PRIVATE KEY has -----BEGIN, and each of its types ends so: -----END PRIVATE KEY-----\n",
		"the words of the others":    "PrivateKey = /run/key, and minisign has a secret key\n",
		"the public key of minisign": "untrusted comment: minisign public key\nbm90IG9uZQ==\nnobody has the secret key\n",
		"a public JSON Web Key":      public,
		"the same in a text":         inJSON(public),
	} {
		if hasPrivateKey([]byte(text)) {
			t.Errorf("%s is refused", name)
		}
	}
}
