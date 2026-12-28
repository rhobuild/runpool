// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
)

// take has the name of an instance for this program, until it is closed or the program
// ends, however it ends. It is that of a socket with no file, which the kernel gives to
// one program of a network: nothing has to be written, so a full disk does not refuse it,
// and nothing is left over. Nobody is answered there.
//
// Neither the name nor the kind of the socket ever changes, or two versions would each
// have a name of their own.
func take(ctx context.Context, instance string) (io.Closer, error) {
	name := "@runpool-controller-" + instance // the first sign says that it has no file
	socket, err := new(net.ListenConfig).Listen(ctx, "unix", name)
	switch {
	case errors.Is(err, syscall.EADDRINUSE):
		return nil, fmt.Errorf("%w (%w)", ErrNotAlone, err)
	case err != nil:
		return nil, fmt.Errorf("take the name of the instance: %w", err)
	}
	return socket, nil
}
