// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package credential

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/legacy/config"
)

// TestARefusalOfAModeSaysWhoOwnsIt: a file that is only closed to others opens to
// its owner alone, and the controller may be another user.
func TestARefusalOfAModeSaysWhoOwnsIt(t *testing.T) {
	for owner, want := range map[uint32]string{0: "refuses; chmod 600, or", 1000: "chown it to uid 0 and chmod 600, or"} {
		err := checkSecretFileMetadata("/run/secrets/token", 0o644, owner, 0, config.CredentialFilePermissionsOwnerOnly)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("a file of user %d: %v; want it to say %q", owner, err, want)
		}
	}
}

// TestTheOwnerIsThatOfTheFile: a file that others may read is trusted only when it
// is of the controller, and this one is of root on every system.
func TestTheOwnerIsThatOfTheFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("this user owns it")
	}
	_, err := Token(nil, config.Credential{
		ID: "gh", TokenFile: "/etc/passwd", FilePermissions: config.CredentialFilePermissionsAllowWorldRead,
	})
	want := fmt.Sprintf("is owned by uid 0, not the controller uid %d", os.Geteuid())
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("a file of root: %v; want it to say %q", err, want)
	}
}

// TestATokenThatTheSystemClosesSaysWhy: the reason of the reader comes whole to
// whoever asked for the token, with the commands that it has.
func TestATokenThatTheSystemClosesSaysWhy(t *testing.T) {
	for why, closed := range map[credential.Reason]func(path string) string{
		credential.ClosedFile:   func(path string) string { return path },
		credential.ClosedFolder: filepath.Dir,
	} {
		t.Run(string(why), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "token")
			if err := os.WriteFile(path, []byte("a-made-up-token"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(closed(path), 0); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := os.Chmod(filepath.Dir(path), 0o700); err != nil { // or nobody removes it
					t.Error(err)
				}
			}()
			if file, err := os.Open(path); err == nil {
				file.Close()
				t.Skip("this user opens a file of any mode")
			}
			_, err := Token(nil, config.Credential{ID: "gh", TokenFile: path})
			if told, ok := errors.AsType[*credential.Unreadable](err); !ok || told.Why != why || told.Owner != uint32(os.Geteuid()) {
				t.Errorf("%v; want %s, of this user", err, why)
			}
		})
	}
}
