// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"archive/tar"
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
	"github.com/rhobuild/runpool/v2/tools/build/iptables"
)

// Where the controller's image holds what it gives to others.
const (
	HelperPath = "/runpool-helper"
	ToolsPath  = "/runpool-tools"
	// Both are of this trial alone. The stand-in takes the place of GitHub's runner.
	GatewayPath = "/gateway"
	StandInPath = "/stand-in"
)

// delivery is the plain tar that a capsule is given before it starts: the
// helper, its order, our iptables and the stand-in, all of root and none
// that another may write.
func delivery(root string, o protocol.Order, aside bool) (*bytes.Buffer, error) {
	text, err := o.Encode()
	if err != nil {
		return nil, err
	}
	tools := protocol.BinFolder
	if aside {
		tools = job.AsideFolder
	}
	var out bytes.Buffer
	archive := tar.NewWriter(&out)
	for _, folder := range []string{"/runpool", tools} {
		if err := archive.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: folder[1:] + "/", Mode: 0o755, Format: tar.FormatPAX}); err != nil {
			return nil, err
		}
	}
	if err := add(archive, protocol.Path, 0o600, text); err != nil {
		return nil, err
	}
	for from, to := range map[string]string{
		HelperPath:                         protocol.HelperPath,
		StandInPath:                        job.StandInPath,
		ToolsPath + "/" + iptables.Program: tools + "/" + iptables.Program,
	} {
		program, err := os.ReadFile(filepath.Join(root, from))
		if err != nil {
			return nil, err
		}
		if err := add(archive, to, 0o755, program); err != nil {
			return nil, err
		}
	}
	for _, name := range iptables.Names() {
		link := &tar.Header{Typeflag: tar.TypeSymlink, Name: tools[1:] + "/" + name, Linkname: iptables.Program, Mode: 0o777, Format: tar.FormatPAX}
		if err := archive.WriteHeader(link); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return &out, nil
}

func add(archive *tar.Writer, path string, mode int64, content []byte) error {
	header := &tar.Header{Typeflag: tar.TypeReg, Name: path[1:], Mode: mode, Size: int64(len(content)), Format: tar.FormatPAX}
	if err := archive.WriteHeader(header); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	_, err := archive.Write(content)
	return err
}
