// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"context"
	"errors"
	"syscall"
)

// opener opens a socket to the kernel that hears the news of some groups, one bit for each.
// The socket closes when the context ends.
type opener func(ctx context.Context, groups uint32) (socket, error)

// socket is as little as the system has to give, so that what is done with it runs anywhere.
type socket interface {
	send(text []byte) error
	// receive waits for the next part. Its text is good until the next call.
	receive() (part, error)
	close()
}

// part is what comes at once.
type part struct {
	text   []byte
	sender uint32 // the port of who sent it. The kernel has 0
	cut    bool   // it was longer than its place
}

// errLost is of what the kernel said and nobody will hear.
var errLost = errors.New("a part of what the kernel said is lost")

// next gives the next part that the kernel sends, whole. What another program sends is
// passed over.
func next(s socket) ([]byte, error) {
	for {
		p, err := s.receive()
		switch {
		case errors.Is(err, syscall.ENOBUFS): // The kernel had no more room for what was not read.
			return nil, errLost
		case err != nil:
			return nil, err
		case p.sender != 0:
			continue
		case p.cut:
			return nil, errLost
		}
		return p.text, nil
	}
}
