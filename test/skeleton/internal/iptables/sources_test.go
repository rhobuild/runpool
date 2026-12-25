// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package iptables

import (
	"encoding/hex"
	"strings"
	"testing"
)

func TestEachSourceIsFixed(t *testing.T) {
	for _, s := range Sources() {
		if sum, err := hex.DecodeString(s.SHA256); err != nil || len(sum) != 32 {
			t.Errorf("%s has the checksum %q", s.Name, s.SHA256)
		}
		if key, err := hex.DecodeString(s.Signer); err != nil || len(key) != 20 {
			t.Errorf("%s has the signer %q", s.Name, s.Signer)
		}
		// The build opens the archive and goes into the folder of this name.
		if !strings.HasPrefix(s.Archive(), s.Folder()+".tar.") {
			t.Errorf("the archive %s does not open into %s", s.Archive(), s.Folder())
		}
	}
}

func TestTheNoticeNamesEachPart(t *testing.T) {
	notice := Notice()
	for _, s := range Sources() {
		for _, needed := range []string{s.Name + " " + s.Version, s.Licence, "licences/" + s.Name, s.URL, s.SHA256} {
			if !strings.Contains(notice, needed) {
				t.Errorf("the notice says nothing of %q", needed)
			}
		}
	}
}
