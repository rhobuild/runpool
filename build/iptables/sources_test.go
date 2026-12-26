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
	if !strings.Contains(notice, PackName) {
		t.Errorf("the notice does not name %s", PackName)
	}
	for _, s := range Sources() {
		for _, needed := range []string{s.Name + " " + s.Version, s.Licence, "licences/" + s.Name, s.URL, s.SHA256} {
			if !strings.Contains(notice, needed) {
				t.Errorf("the notice says nothing of %q", needed)
			}
		}
	}
}

func TestEachArchitectureIsFixed(t *testing.T) {
	for _, one := range targets {
		if sum, ok := Checksum(one.architecture); !ok || sum != one.sha256 {
			t.Errorf("the program for %s has the checksum %q and not %q", one.architecture, sum, one.sha256)
		}
		if sum, err := hex.DecodeString(one.sha256); err != nil || len(sum) != 32 {
			t.Errorf("the program for %s has the checksum %q", one.architecture, one.sha256)
		}
		if _, digest, _ := strings.Cut(one.image, "@sha256:"); len(digest) != 64 {
			t.Errorf("the build image for %s is %q, which is no digest", one.architecture, one.image)
		}
	}
	if sum, ok := Checksum("riscv64"); ok || sum != "" {
		t.Errorf("an architecture with no program has the checksum %q", sum)
	}
}
