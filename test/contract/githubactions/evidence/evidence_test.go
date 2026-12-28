// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package evidence_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/evidence"
)

type seen struct {
	Job  string `json:"job"`
	Kept string `json:"kept"`
}

func TestEvidenceIsKept(t *testing.T) {
	folder := evidence.Folder{Path: filepath.Join(t.TempDir(), "made", "with it"), Secrets: []secret.Text{{}, secret.Hide("of-this-call")}}
	want := seen{Job: "6a3f0c1e-7d1b-5c1e-8f55-2f4f3c9d7a10", Kept: strings.Repeat("0f", 32)}
	if err := folder.Keep("one.json", want); err != nil {
		t.Fatal(err)
	}
	document, err := os.ReadFile(filepath.Join(folder.Path, "one.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got seen
	if err := json.Unmarshal(document, &got); err != nil || got != want {
		t.Errorf("it kept %s, %v", document, err)
	}
}

// GitHub hides a secret in the log of a run and in no file of it.
func TestEvidenceWithATokenIsNotWritten(t *testing.T) {
	some := strings.Repeat("aB3", 13)
	secrets := []secret.Text{{}, secret.Hide("of-this-call"), secret.Hide("another&one<of\nit")}
	for name, text := range map[string]string{
		"a token of this call":       "it said of-this-call once",
		"one that JSON changes":      "it said another&one<of\nit once",
		"one of an installation":     "ghs_" + some,
		"one of the newer form":      "ghs_5_" + some[:10] + "." + some,
		"one of a person":            "ghp_" + some,
		"one of a person, with ends": "github_pat_" + some,
		"what is signed":             "eyJ" + some + "." + some,
		"a key":                      "-----BEGIN RSA PRIVATE KEY-----\n" + some,
	} {
		t.Run(name, func(t *testing.T) {
			folder := evidence.Folder{Path: t.TempDir(), Secrets: secrets}
			err := folder.Keep("one.json", seen{Kept: text})
			if err == nil || strings.Contains(err.Error(), some) || strings.Contains(err.Error(), "of-this-call") {
				t.Errorf("it gave %v", err)
			}
			if left, err := os.ReadDir(folder.Path); err != nil || len(left) > 0 {
				t.Errorf("it left %v, %v", left, err)
			}
		})
	}
}

func TestEvidenceThatIsNotWrittenIsAnError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (evidence.Folder{Path: file}).Keep("one.json", seen{}); err == nil {
		t.Error("nothing was kept, and nothing says so")
	}
}
