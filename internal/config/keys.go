// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"bytes"
	"encoding/base64"
	"regexp"
	"slices"
)

// ofKeys are the words by which each form of a private key says that it is one, and what
// has to stand around them where the words alone may be of a text about keys. Nothing
// asks whether what follows is whole.
var ofKeys = []struct {
	words  string
	around *regexp.Regexp
}{
	{"PRIVATE KEY", regexp.MustCompile(`-{4,} ?BEGIN (?:-?[ -,.-~])*PRIVATE KEY`)}, // PEM of any type, OpenPGP and SSH
	{"PuTTY-User-Key-File-", nil},
	{"AGE-SECRET-KEY-", nil},
	{"secret key", regexp.MustCompile(`untrusted comment: [^\r\n]*secret key`)}, // minisign and signify
	{"PrivateKey", regexp.MustCompile(`PrivateKey\s*=\s*[A-Za-z0-9+/]{43}=`)},   // WireGuard
	{`"kty`, regexp.MustCompile(`"d\\*"\s*:\s*\\*"`)},                           // JSON Web Key, also in a text of JSON
}

// maxLayers is how many times a key may have been written in base64. A Secret of
// Kubernetes has it twice, when it holds the configuration of a client.
const maxLayers = 2

// hasPrivateKey looks for a private key that says that it is one, wherever it stands in a
// file: as it is, in UTF-16, or in base64.
func hasPrivateKey(data []byte) bool { return keyIn(data, maxLayers) }

// keyIn looks in a text, and in what it says when it is base64. Four letters of that are
// three bytes, and what stands before may have any length, so it is read from each of the
// first four letters on: one of the readings has the key, and the others are noise.
func keyIn(text []byte, layers int) bool {
	text = slices.DeleteFunc(bytes.Clone(text), func(b byte) bool { return b == 0 }) // UTF-16 has one beside each letter
	for _, key := range ofKeys {
		if bytes.Contains(text, []byte(key.words)) && (key.around == nil || key.around.Match(text)) {
			return true
		}
	}
	if layers == 0 {
		return false
	}
	letters := lettersOf(text)
	for from := range min(4, len(letters)) {
		reading := letters[from:]
		plain, err := base64.StdEncoding.AppendDecode(nil, reading[:len(reading)/4*4])
		if err == nil && keyIn(plain, layers-1) {
			return true
		}
	}
	return false
}

// lettersOf leaves of a text the letters of base64, so that nothing which breaks its lines
// is among them, also as JSON writes that. The two that addresses have in the place of two
// others become those: without them, what follows would no longer stand where it did.
func lettersOf(text []byte) []byte {
	text = bytes.ReplaceAll(bytes.ReplaceAll(text, []byte(`\n`), nil), []byte(`\r`), nil)
	return bytes.Map(func(letter rune) rune {
		switch {
		case letter >= '0' && letter <= '9', letter >= 'A' && letter <= 'Z', letter >= 'a' && letter <= 'z', letter == '+', letter == '/':
			return letter
		case letter == '-':
			return '+'
		case letter == '_':
			return '/'
		}
		return -1
	}, text)
}
