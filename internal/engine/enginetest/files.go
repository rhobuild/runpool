// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"strings"
	"testing/fstest"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// Copy closes a tar that can be closed, whatever comes of it, as a client of HTTP
// does with what it sends. So whoever writes the other end never waits for ever.
func (e *Engine) Copy(ctx context.Context, id string, plainTar io.Reader) error {
	if open, ok := plainTar.(io.Closer); ok {
		defer open.Close()
	}
	_, err := ask(ctx, e, Copy, func(ctx context.Context) (none, error) {
		if err := e.receive(id, nil); err != nil { // before anybody reads the tar
			return none{}, err
		}
		files, err := unpack(ctx, plainTar)
		if err != nil {
			return none{}, fmt.Errorf("copy into the container %s: %w", engine.ShortID(id), err)
		}
		return none{}, e.receive(id, files)
	})
	return err
}

// receive puts files in a container that may still have some.
func (e *Engine) receive(id string, files fstest.MapFS) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.containerOf(id)
	switch {
	case err != nil:
		return err
	case !c.state.Started.IsZero():
		return fmt.Errorf("copy into the container %q, which started already", c.spec.Name)
	case c.spec.ReadOnly: // an engine writes there no more than the container does
		return fmt.Errorf("copy into the container %q, whose root is read only", c.spec.Name)
	}
	maps.Copy(c.files, files)
	return nil
}

// unpack gives the files of a tar. When its context ends first it leaves whoever
// reads the tar behind, as the client of an engine does.
func unpack(ctx context.Context, plainTar io.Reader) (files fstest.MapFS, err error) {
	read := make(chan struct{})
	all, broken := fstest.MapFS{}, error(nil)
	go func() {
		defer close(read)
		broken = untar(plainTar, all)
	}()
	select {
	case <-read:
		return all, broken
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

func untar(plainTar io.Reader, all fstest.MapFS) error {
	for files := tar.NewReader(plainTar); ; {
		head, err := files.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		text, err := io.ReadAll(files)
		if err != nil {
			return fmt.Errorf("%q: %w", head.Name, err)
		}
		switch head.Typeflag {
		case tar.TypeDir, tar.TypeReg:
		case tar.TypeSymlink:
			text = []byte(head.Linkname) // where a MapFS has it
		default:
			return fmt.Errorf("%q is no file, folder or symbolic link", head.Name)
		}
		all[strings.TrimPrefix(path.Clean("/"+head.Name), "/")] = &fstest.MapFile{Data: text, Mode: head.FileInfo().Mode()}
	}
}
