// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"maps"
	"net/netip"
	"testing"
	"testing/fstest"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

func anOrder() protocol.Order {
	return protocol.Order{
		Version: protocol.Version, Gateway: netip.MustParseAddr("10.202.0.2"), User: "runner", Folder: "/home/runner",
		Runner: []string{"/home/runner/run.sh"}, Listener: "/home/runner/bin/Runner.Listener", Wait: 1,
	}
}

// TestWhatACapsuleIsGivenIsRootsAlone: a job is another user until it asks for more, and it
// changes neither the helper nor the programs of its Docker, and does not read the order.
func TestWhatACapsuleIsGivenIsRootsAlone(t *testing.T) {
	var out bytes.Buffer
	if err := pack(&out, image(), anOrder(), []File{{Path: "/etc/a", Content: secret.Hide(given)}, {Path: "/etc/b", Execute: true}}); err != nil {
		t.Fatal(err)
	}
	type entry struct {
		kind byte
		mode int64
		link string
	}
	got, text := map[string]entry{}, map[string]string{}
	for archive := tar.NewReader(&out); ; {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Uid != 0 || header.Gid != 0 || header.Uname != "" {
			t.Errorf("%s is of %d:%d", header.Name, header.Uid, header.Gid)
		}
		content, err := io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
		got[header.Name], text[header.Name] = entry{header.Typeflag, header.Mode, header.Linkname}, string(content)
	}
	want := map[string]entry{
		"runpool/":                   {tar.TypeDir, 0o755, ""},
		"runpool/order.json":         {tar.TypeReg, 0o600, ""},
		"runpool/helper":             {tar.TypeReg, 0o755, ""},
		"runpool/files/":             {tar.TypeDir, 0o755, ""},
		"runpool/files/0":            {tar.TypeReg, 0o600, ""},
		"runpool/files/1":            {tar.TypeReg, 0o600, ""},
		"runpool/bin/":               {tar.TypeDir, 0o755, ""},
		"runpool/bin/xtables":        {tar.TypeReg, 0o755, ""},
		"runpool/bin/iptables":       {tar.TypeSymlink, 0o777, "xtables"},
		"runpool/bin/licences/":      {tar.TypeDir, 0o755, ""},
		"runpool/bin/licences/a.txt": {tar.TypeReg, 0o644, ""},
	}
	if !maps.Equal(got, want) {
		t.Errorf("it holds %v, want %v", got, want)
	}
	if text["runpool/helper"] != "the helper" || text["runpool/bin/xtables"] != "the program" || text["runpool/files/0"] != given {
		t.Errorf("the files have %q", text)
	}
	if order, err := protocol.Decode([]byte(text["runpool/order.json"])); err != nil || order.Gateway != anOrder().Gateway {
		t.Errorf("the order is %+v, %v", order, err)
	}
}

func TestACapsuleIsNotGivenAPart(t *testing.T) {
	whole := image().(fstest.MapFS)
	for _, name := range []string{"runpool-helper", "runpool-tools"} {
		files := maps.Clone(whole)
		maps.DeleteFunc(files, func(path string, _ *fstest.MapFile) bool {
			return path == name || len(path) > len(name) && path[:len(name)] == name
		})
		if err := pack(io.Discard, files, anOrder(), nil); err == nil {
			t.Errorf("without %s it is packed", name)
		}
	}
	order := anOrder()
	order.User = ""
	if err := pack(io.Discard, whole, order, nil); err == nil {
		t.Error("an order that names no user is packed")
	}
}
