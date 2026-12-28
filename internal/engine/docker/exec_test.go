// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"net"
	"testing"
	"testing/synctest"

	"github.com/moby/moby/client"
)

// TestAProgramIsLeftWhenItsContextEnds: the context of the client ends no connection that
// Docker handed over. A program that hangs would hold every launch.
func TestAProgramIsLeftWhenItsContextEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		here, there := net.Pipe()
		defer there.Close()
		ctx, cancel := context.WithCancel(t.Context())
		defer closeOnDone(ctx, client.ExecAttachResult{HijackedResponse: client.NewHijackedResponse(here, "")})()
		read := make(chan error, 1)
		go func() {
			_, err := there.Read(make([]byte, 1))
			read <- err
		}()
		cancel()
		if synctest.Wait(); len(read) != 1 {
			t.Error("the connection is open yet")
		}
	})
}
