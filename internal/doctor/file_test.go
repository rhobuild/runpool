// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package doctor

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestWhatTheConfigurationWarnsOfIsTold, and is no reason to end with a no. A key that others may read would
// else be told as one that can be read, and nothing more.
func TestWhatTheConfigurationWarnsOfIsTold(t *testing.T) {
	folder := t.TempDir()
	token, file := filepath.Join(folder, "token"), filepath.Join(folder, "config.yaml")
	for path, text := range map[string]string{token: "a-made-up-token", file: "apiVersion: runpool.rhobuild.com/v2\nisolation: none\nreserve: {cpu: 1, memory: 1GiB, freeDisk: 1GiB}\n" +
		"profiles: [{name: a, cpu: 1, memory: 1GiB}]\ntargets: [{urls: [https://github.com/acme/one], credential: github, profiles: [a]}]\n" +
		"credentials: [{name: github, githubTokenFile: " + token + ", unsafeFilePermissions: true}]\n"} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var all Report
	File{Path: file, Folder: folder, Architecture: "amd64"}.Look(t.Context(), func(one Finding) { all = append(all, one) })
	if all.Failed() || !slices.ContainsFunc(all, func(one Finding) bool { return one.Verdict == Warning && one.About == "the configuration" }) {
		t.Errorf("it says %+v", all)
	}
}
