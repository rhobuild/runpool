// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"unicode/utf16"
)

func inUTF16(text string) string {
	var all []byte
	for _, unit := range utf16.Encode([]rune("\ufeff" + text)) {
		all = append(all, byte(unit), byte(unit>>8))
	}
	return string(all)
}

// lines breaks a text as the programs that write base64 do.
func lines(text, end string) string {
	var all strings.Builder
	for len(text) > 76 {
		all.WriteString(text[:76] + end)
		text = text[76:]
	}
	return all.String() + text + end
}

// TestNoJobGetsAPrivateKey, in no form that says that it is one. None of these is one.
func TestNoJobGetsAPrivateKey(t *testing.T) {
	const pem = "-----BEGIN RSA PRIVATE KEY-----\nbm90IGE=\n-----END RSA PRIVATE KEY-----\n"
	const certificate = "-----BEGIN CERTIFICATE-----\nbm90IG9uZQ==\n-----END CERTIFICATE-----\n"
	const public = "-----BEGIN PUBLIC KEY-----\nbm90IG9uZQ==\n-----END PUBLIC KEY-----\n"
	const minisign = "untrusted comment: minisign encrypted secret key\nbm90IG9uZQ==\n"
	const ofClient = `{"kty": "OKP", "crv": "Ed25519", "x": "bm90IG9uZQ"}`
	const ofOne = `{"kty": "OKP", "crv": "Ed25519", "x": "bm90IG9uZQ", "d": "bm90IG9uZQ"}`
	in64 := func(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }
	inJSON := func(text string) string {
		return `{"key": "` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(text) + `"}`
	}
	client := "client-certificate-data: " + in64(certificate) + "\nclient-key-data: " + in64(pem) + "\n"
	keys := map[string]string{
		"PEM":                             pem,
		"PEM of any type":                 "-----BEGIN PRIVATE KEY-----\n",
		"PEM of OpenSSH":                  "-----BEGIN OPENSSH PRIVATE KEY-----\n",
		"PEM of a type with a hyphen":     "-----BEGIN A-B PRIVATE KEY-----\n",
		"PEM after a mark of byte order":  "\ufeff" + pem,
		"PEM after spaces":                " \t\r\n   " + pem,
		"PEM with the line ends of a Mac": strings.ReplaceAll("first\n"+pem, "\n", "\r"),
		"PEM after a certificate":         certificate + pem,
		"PEM in the middle of a line":     `{"certificate": "` + strings.ReplaceAll(certificate+pem, "\n", `\n`) + `"}`,
		"PEM far into the file":           strings.Repeat("a\n", 500_000) + pem,
		"PEM in UTF-16":                   inUTF16(pem),
		"PEM in base64":                   client,
		"PEM in base64, in UTF-16":        inUTF16(client),
		"PEM in UTF-16, in base64":        in64(inUTF16(pem)),
		"PEM in base64, twice":            "config: " + in64(client) + "\n",
		"PEM in base64, by lines in JSON": `{"content": "` + lines(in64(strings.Repeat("a", 40)+pem), `\n`) + `"}`,
		"PEM in base64, Windows, in JSON": `{"content": "` + lines(in64(strings.Repeat("a", 40)+pem), `\r\n`) + `"}`,
		"PEM in the base64 of an address": base64.URLEncoding.EncodeToString([]byte("??>>~~" + pem)),
		"OpenPGP":                         "-----BEGIN PGP PRIVATE KEY BLOCK-----\n",
		"SSH":                             "---- BEGIN SSH2 ENCRYPTED PRIVATE KEY ----\n",
		"PuTTY":                           "PuTTY-User-Key-File-3: ssh-ed25519\n",
		"age":                             "# a comment\nAGE-SECRET-KEY-1NOTONE\n",
		"age, of another kind":            "AGE-SECRET-KEY-PQ-1NOTONE\n",
		"minisign":                        minisign,
		"minisign in base64":              in64(minisign),
		"signify":                         "untrusted comment: a name secret key\nbm90IG9uZQ==\n",
		"WireGuard":                       "[Interface]\nPrivateKey = " + in64(strings.Repeat("a", 32)) + "\n",
		"WireGuard, as systemd writes it": "[WireGuard]\nPrivateKey=" + in64(strings.Repeat("a", 32)) + "\n",
		"a JSON Web Key":                  ofOne,
		"a JSON Web Key, more spaces":     strings.ReplaceAll(ofOne, `:`, ` : `),
		"a JSON Web Key in a text":        inJSON(ofOne),
		"a JSON Web Key in a text, twice": inJSON(inJSON(ofOne)),
	}
	// What stands before a key moves its letters in base64, and so do the ends of the lines.
	for before := range 4 {
		bundle := in64(certificate + strings.Repeat("a", 50+before) + "\n" + pem)
		for how, text := range map[string]string{"one line": bundle, "lines": lines(bundle, "\n"), "lines of Windows, inside": lines(bundle, "\r\n    ")} {
			keys[fmt.Sprintf("PEM in base64, after %d bytes more, in %s", before, how)] = "a: " + text
		}
		// Base64 has + and / for some of these three, or - and _ in an address.
		named := []byte(strings.Replace(ofOne, `"x"`, `"kid": "`+strings.Repeat("a", before)+`>?~", "x"`, 1))
		keys[fmt.Sprintf("a JSON Web Key in base64, with a name after %d letters", before)] = base64.StdEncoding.EncodeToString(named)
		keys[fmt.Sprintf("the same in the base64 of an address, after %d", before)] = base64.URLEncoding.EncodeToString(named)
		ofAnyType := []byte(strings.Repeat("a", before) + "-----BEGIN ~ PRIVATE KEY-----\n") // and ~ is - there
		keys[fmt.Sprintf("PEM of any type in the base64 of an address, after %d", before)] = base64.URLEncoding.EncodeToString(ofAnyType)
	}
	for name, text := range keys {
		if !hasPrivateKey([]byte(text)) {
			t.Errorf("%s is taken for a job", name)
		}
	}
	for name, text := range map[string]string{
		"nothing":                         "",
		"a certificate":                   certificate,
		"a public key":                    public,
		"the words alone":                 "a PRIVATE KEY has -----BEGIN, and each of its types ends so\n",
		"the words of the others":         "PrivateKey = /run/key, and minisign has a secret key\n",
		"a certificate and then the word": `{"certificate": "` + strings.ReplaceAll(certificate, "\n", `\n`) + `", "note": "it has no PRIVATE KEY"}`,
		"a certificate in base64":         "certificate-authority-data: " + in64(certificate) + "\n",
		"the end of one alone":            "-----END PRIVATE KEY-----\n",
		"the public key of minisign":      "untrusted comment: minisign public key\nbm90IG9uZQ==\n",
		"the same, and then the words":    "untrusted comment: minisign public key\nbm90IG9uZQ==\nnobody has the secret key\n",
		"the same, by lines of a Mac":     "untrusted comment: minisign public key\rbm90IG9uZQ==\rnobody has the secret key\r",
		"the peer of WireGuard":           "[Peer]\nPublicKey = " + in64(strings.Repeat("a", 32)) + "\n",
		"a public JSON Web Key":           ofClient,
		"a public JSON Web Key in a text": inJSON(ofClient),
	} {
		if hasPrivateKey([]byte(text)) {
			t.Errorf("%s is refused", name)
		}
	}
}
